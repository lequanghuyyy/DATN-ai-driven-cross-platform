package products

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// ImportRow is one line of the file, with the line number it came from.
//
// The number travels with the row everywhere, including into the error list. An importer that
// reports "row 3 is invalid" without saying which line 3 is — counting from the header, or
// excluding blanks — sends the operator back to the file to count. That round trip is the
// difference between a tool that gets used and one that gets abandoned.
type ImportRow struct {
	RowNumber  int    `json:"row_number"`
	MasterSKU  string `json:"master_sku"`
	VariantSKU string `json:"variant_sku"`
	Name       string `json:"name"`
	Category   string `json:"category"`
	Brand      string `json:"brand"`
	Color      string `json:"color"`
	Size       string `json:"size"`
	Currency   string `json:"currency"`
}

// ImportProblem is one rejected line. The row it names is echoed back so the caller can render
// it beside the message rather than holding the file in memory to look it up.
type ImportProblem struct {
	RowNumber int    `json:"row_number"`
	SKU       string `json:"sku,omitempty"`
	Field     string `json:"field,omitempty"`
	Message   string `json:"message"`
}

// Error makes a problem usable as an error value, which is what lets the write path return the
// first failing line without inventing a second type for it. The message names the line, because
// an operator reading only a log line has no other way to find the offending row.
func (p *ImportProblem) Error() string {
	if p == nil {
		return ""
	}
	if p.SKU != "" {
		return fmt.Sprintf("line %d (%s): %s", p.RowNumber, p.SKU, p.Message)
	}
	return fmt.Sprintf("line %d: %s", p.RowNumber, p.Message)
}

// ImportResult separates what was written from what was refused.
//
// A single count would force the caller to guess which is which, and the two call for opposite
// responses: one means "your file is fine", the other means "fix these lines". They are
// published separately, and `dry_run` says which of the two this is.
type ImportResult struct {
	BatchID    string          `json:"batch_id"`
	DryRun     bool            `json:"dry_run"`
	Created    int             `json:"created"`
	Attached   int             `json:"attached"`
	Unchanged  int             `json:"unchanged"`
	Rejected   int             `json:"rejected"`
	Problems   []ImportProblem `json:"problems"`
	ImportTime time.Time       `json:"imported_at"`
}

// Import is all-or-nothing per FILE, not per line.
//
// That is a deliberate choice and it is the one worth arguing about. A file with 400 good rows
// and one bad one has two defensible outcomes: import the 400 and report the 1, or import none
// and report the 1. This API takes the second, because a catalogue import is not a feed — a
// human produced it, a human reviews it, and a partially applied file is a catalogue whose
// state nobody can reproduce from the file that made it. Dry run answers the other half: it
// reports every problem without writing anything, so the fix loop costs no import.
var importColumns = []string{"master_sku", "variant_sku", "name", "category", "brand", "color", "size", "currency"}

func (s *Service) Import(ctx context.Context, reader io.Reader, dryRun bool, maxRows int, keys ...string) (ImportResult, error) {
	if s == nil || s.pool == nil {
		return ImportResult{}, ErrUnavailable
	}
	if maxRows <= 0 {
		maxRows = 1000
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return ImportResult{}, err
	}
	rows, err := parseImport(strings.NewReader(string(raw)), maxRows)
	if err != nil {
		return ImportResult{}, err
	}

	if dryRun {
		batchID, err := dbgen.New(s.pool).NewImportBatchID(ctx)
		if err != nil {
			return ImportResult{}, err
		}
		result := ImportResult{BatchID: batchID, DryRun: true, Problems: make([]ImportProblem, 0), ImportTime: time.Now().UTC()}
		// No transaction, no writes. The dry run still resolves identities against the live
		// catalogue, because "this master SKU already exists" is the single most common
		// rejection and reporting it without the write is the entire point of the mode.
		problems, created, attached, unchanged, err := s.inspect(ctx, rows)
		if err != nil {
			return ImportResult{}, err
		}
		result.Problems = problems
		result.Created = created
		result.Attached = attached
		result.Unchanged = unchanged
		result.Rejected = len(problems)
		return result, nil
	}
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		return ImportResult{}, ErrValidation
	}
	key := keys[0]
	csvHash := sha256.Sum256(raw)
	hash, err := fingerprint(struct {
		CSVHash [32]byte `json:"csv_sha256"`
		MaxRows int      `json:"max_rows"`
	}{CSVHash: csvHash, MaxRows: maxRows})
	if err != nil {
		return ImportResult{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ImportResult{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: "product_import", RequestKey: key, Fingerprint: hash, Reason: "",
	})
	if err != nil {
		return ImportResult{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: "product_import", RequestKey: key})
		if err != nil {
			return ImportResult{}, err
		}
		if saved.Fingerprint != hash {
			return ImportResult{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return ImportResult{}, ErrInconsistent
		}
		return decodeImportResult(saved.Response)
	}
	batchID, err := q.NewImportBatchID(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	result := ImportResult{BatchID: batchID, Problems: make([]ImportProblem, 0), ImportTime: time.Now().UTC()}
	for _, row := range rows {
		action, problem, err := s.applyLine(ctx, q, batchID, row)
		if err != nil {
			return ImportResult{}, err
		}
		if problem != nil {
			// The whole file rolls back. That is the decision this service documents: a
			// catalogue import is a human artefact under review, and a half-applied file is a
			// catalogue nobody can reproduce from the file that produced it.
			return ImportResult{}, problem
		}
		switch action {
		case "created":
			result.Created++
		case "attached":
			result.Attached++
		default:
			result.Unchanged++
		}
	}
	body, err := json.Marshal(result)
	if err != nil {
		return ImportResult{}, err
	}
	if changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "product_import", RequestKey: key, HttpStatus: 200, Response: body,
	}); err != nil {
		return ImportResult{}, err
	} else if changed != 1 {
		return ImportResult{}, ErrInconsistent
	}
	if err := tx.Commit(ctx); err != nil {
		return ImportResult{}, err
	}
	return result, nil
}

// inspect is the read-only half, shared with the write path's own pre-checks so the two cannot
// disagree about what a file means.
func (s *Service) inspect(ctx context.Context, rows []ImportRow) ([]ImportProblem, int, int, int, error) {
	problems := make([]ImportProblem, 0)
	created, attached, unchanged := 0, 0, 0
	// Master SKUs this file has already accounted for as new. Without it, line 2 of a file
	// whose line 1 created the product would be reported as "create" too, because the dry run
	// reads the live catalogue and the write it is predicting has not happened. A dry run that
	// disagrees with its own commit is worse than no dry run: the operator reviews numbers
	// that will not be what they get.
	pending := make(map[string]bool, len(rows))
	for _, row := range rows {
		action, problem, err := s.classify(ctx, dbgen.New(s.pool), row, pending)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		if problem != nil {
			problems = append(problems, *problem)
			continue
		}
		switch action {
		case "created":
			created++
			pending[row.MasterSKU] = true
		case "attached":
			attached++
		default:
			unchanged++
		}
	}
	sort.SliceStable(problems, func(i, j int) bool { return problems[i].RowNumber < problems[j].RowNumber })
	return problems, created, attached, unchanged, nil
}

func (s *Service) classify(ctx context.Context, q *dbgen.Queries, row ImportRow, pending map[string]bool) (string, *ImportProblem, error) {
	variant, variantErr := q.FindVariantBySKU(ctx, row.VariantSKU)
	if variantErr != nil && !errors.Is(variantErr, pgx.ErrNoRows) {
		return "", nil, variantErr
	}
	// A master SKU this file already treats as new stands in for the row the commit would
	// create, so the second colourway of line 1 is reported as an attachment rather than a
	// second product.
	if pending != nil && pending[row.MasterSKU] {
		if variantErr == nil {
			return "", importConflict(row, "variant_sku", "this SKU already belongs to another product; a SKU is sold under exactly one product"), nil
		}
		return "attached", nil, nil
	}
	productID, err := q.FindProductByMasterSKU(ctx, row.MasterSKU)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", nil, err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if variantErr == nil {
			return "", importConflict(row, "variant_sku", "this SKU already belongs to another product; a SKU is sold under exactly one product"), nil
		}
		return "created", nil, nil
	}
	if variantErr == nil {
		if variant.ProductID != productID {
			return "", importConflict(row, "variant_sku", "this SKU already belongs to another product; a SKU is sold under exactly one product"), nil
		}
	}
	attributeVariantID, attributeErr := q.FindVariantByAttributes(ctx, dbgen.FindVariantByAttributesParams{ProductID: productID, Color: row.Color, Size: row.Size})
	if attributeErr != nil && !errors.Is(attributeErr, pgx.ErrNoRows) {
		return "", nil, attributeErr
	}
	if variantErr == nil {
		if attributeErr == nil && attributeVariantID != variant.ID {
			return "", importConflict(row, "color,size", "this color and size already belong to another SKU under the product"), nil
		}
		return "unchanged", nil, nil
	}
	if attributeErr == nil {
		return "", importConflict(row, "color,size", "this color and size already belong to another SKU under the product"), nil
	}
	return "attached", nil, nil
}

func (s *Service) applyLine(ctx context.Context, q *dbgen.Queries, batchID string, row ImportRow) (string, *ImportProblem, error) {
	// Identity is resolved separately for the product and for the variant, because a line can
	// do either, both, or neither. Conflating them into one verdict is how a product ends up
	// created with no sellable variant under it — a catalogue row nothing can be reserved
	// against, which is the one outcome the caller would never have predicted from a row that
	// said "created".
	action, problem, err := s.classify(ctx, q, row, nil)
	if problem != nil || err != nil {
		return "", problem, err
	}
	productID := ""
	if action == "created" {
		productID, err = q.CreateImportedProduct(ctx, dbgen.CreateImportedProductParams{
			Name: row.Name, Category: row.Category, Brand: row.Brand,
			MasterSKU: row.MasterSKU, Currency: row.Currency,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return "", importConflict(row, "master_sku", "this master SKU already belongs to another product"), nil
			}
			return "", nil, err
		}
	} else {
		productID, err = q.FindProductByMasterSKU(ctx, row.MasterSKU)
		if err != nil {
			return "", nil, err
		}
	}
	if action != "unchanged" {
		if _, err := q.AttachImportedVariant(ctx, dbgen.AttachImportedVariantParams{
			ProductID: productID, SKU: row.VariantSKU, Color: row.Color, Size: row.Size,
		}); err != nil {
			if isUniqueViolation(err) {
				return "", importConflict(row, "variant_sku", "the SKU or color and size already exist"), nil
			}
			return "", nil, err
		}
	}

	// The audit names the product-level action, which is what a reader of the history asks
	// about. The variant is recorded as part of that action rather than as its own row, so
	// "which lines did this file touch" has one answer instead of two.
	if _, err := q.RecordImportLine(ctx, dbgen.RecordImportLineParams{
		ImportBatchID: batchID,
		RowNumber:     int32(row.RowNumber),
		ProductID:     productID,
		SKU:           row.VariantSKU,
		Action:        action,
	}); err != nil {
		return "", nil, err
	}
	return action, nil, nil
}

func importConflict(row ImportRow, field, message string) *ImportProblem {
	return &ImportProblem{RowNumber: row.RowNumber, SKU: row.VariantSKU, Field: field, Message: message}
}

// parseImport reads the file into rows, validating each one.
//
// Parsing and validation are one pass on purpose: a caller learns every problem with its line
// number in a single response, instead of discovering row 2 is bad, fixing it, and then
// finding row 200 is also bad.
func parseImport(reader io.Reader, maxRows int) ([]ImportRow, error) {
	csvReader := csv.NewReader(reader)
	csvReader.FieldsPerRecord = -1
	csvReader.TrimLeadingSpace = true
	csvReader.ReuseRecord = false

	header, err := csvReader.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, ErrValidation
		}
		return nil, ErrValidation
	}
	index := make(map[string]int, len(header))
	for position, column := range header {
		index[strings.ToLower(strings.TrimSpace(column))] = position
	}
	for _, required := range []string{"master_sku", "variant_sku", "name"} {
		if _, present := index[required]; !present {
			return nil, fmt.Errorf("%w: header is missing %s", ErrValidation, required)
		}
	}
	cell := func(record []string, column string) string {
		position, present := index[column]
		if !present || position >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[position])
	}

	rows := make([]ImportRow, 0, 32)
	seen := make(map[string]int)
	seenAttributes := make(map[string]int)
	line := 1
	for {
		record, err := csvReader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: line %d is not readable as CSV", ErrValidation, line+1)
		}
		line++
		// A blank line is skipped, not rejected. A spreadsheet export ends with one, and
		// failing a file because of its trailing newline is the kind of bug that makes an
		// operator stop trusting the importer.
		if len(record) == 0 || (len(record) == 1 && strings.TrimSpace(record[0]) == "") {
			continue
		}
		if len(rows) >= maxRows {
			return nil, fmt.Errorf("%w: the file has more than %d rows", ErrValidation, maxRows)
		}
		row := ImportRow{
			RowNumber:  line,
			MasterSKU:  cell(record, "master_sku"),
			VariantSKU: cell(record, "variant_sku"),
			Name:       cell(record, "name"),
			Category:   cell(record, "category"),
			Brand:      cell(record, "brand"),
			Color:      cell(record, "color"),
			Size:       cell(record, "size"),
			Currency:   cell(record, "currency"),
		}
		if row.Currency == "" {
			row.Currency = "VND"
		}
		if problem := validateImportRow(row); problem != nil {
			return nil, fmt.Errorf("%w: line %d: %s: %s", ErrValidation, line, problem.Field, problem.Message)
		}
		if previous, duplicate := seen[row.VariantSKU]; duplicate {
			return nil, fmt.Errorf("%w: line %d repeats the SKU from line %d", ErrValidation, line, previous)
		}
		seen[row.VariantSKU] = line
		attributes := row.MasterSKU + "\x00" + row.Color + "\x00" + row.Size
		if previous, duplicate := seenAttributes[attributes]; duplicate {
			return nil, fmt.Errorf("%w: line %d repeats master_sku, color and size from line %d", ErrValidation, line, previous)
		}
		seenAttributes[attributes] = line
		rows = append(rows, row)
	}
	return rows, nil
}

func validateImportRow(row ImportRow) *ImportProblem {
	problem := func(field, message string) *ImportProblem {
		return &ImportProblem{RowNumber: row.RowNumber, SKU: row.VariantSKU, Field: field, Message: message}
	}
	if !variantSKUPattern.MatchString(row.MasterSKU) {
		return problem("master_sku", "must match ^[A-Z0-9][A-Z0-9._-]{0,63}$")
	}
	if !variantSKUPattern.MatchString(row.VariantSKU) {
		return problem("variant_sku", "must match ^[A-Z0-9][A-Z0-9._-]{0,63}$")
	}
	if strings.TrimSpace(row.Name) == "" {
		return problem("name", "a product with no name cannot be shelved")
	}
	if utf8.RuneCountInString(row.Name) > 200 {
		return problem("name", "a product name is at most 200 characters")
	}
	if !variantColorPattern.MatchString(row.Color) {
		return problem("color", "must match ^[A-Z0-9][A-Z0-9._-]{0,63}$")
	}
	if !variantSizePattern.MatchString(row.Size) {
		return problem("size", "must match ^[A-Z0-9][A-Z0-9._-]{0,31}$")
	}
	if row.Currency != "VND" {
		return problem("currency", "must be VND")
	}
	return nil
}

func decodeImportResult(raw []byte) (ImportResult, error) {
	var result ImportResult
	if err := json.Unmarshal(raw, &result); err != nil || !validUUID(result.BatchID) || result.DryRun || result.Problems == nil {
		return ImportResult{}, ErrInconsistent
	}
	return result, nil
}
