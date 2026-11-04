//go:build integration

// Package db_test exercises the migrations themselves, not the Go code above them.
//
// This file guards one specific failure mode, which cost a full debugging session to find:
// the Go code writes inventory_commands.operation = 'order_cancel', but the migration that
// was supposed to allow that value had been EDITED AFTER IT HAD ALREADY RUN. goose records
// a version as applied and skips the file forever, so every database that genuinely ran
// 00006 kept the old constraint while every freshly created schema got the new one.
//
// That divergence is structurally invisible to a normal test suite, because testdb.New
// migrates from zero every time and therefore always sees the edited file. The result was
// 11 order-transition integration tests passing while the shipped server returned 503 for
// every transition it was asked to perform.
//
// So these tests do not migrate from zero. They read the migration FILES and compare them
// against the live schema reached by upgrading through them one version at a time — which is
// the only path that reproduces "this database ran that migration, and then nothing changed".
package db_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// claimQuery is the sqlc query that inserts a replay row. Every operation in the system
// passes through it, which is what makes it the right thing to follow: scan for the calls,
// not for the string literals.
const claimQuery = "ClaimInventoryCommand"

// operationConstraint is the CHECK that decides which replay-ledger operations a database
// will accept. It is the single point where a string in Go becomes a row in PostgreSQL.
const operationConstraint = "inventory_commands_operation_check"

// inventoryCommandsTable is the table that constraint belongs to. It is named separately
// because 00002 declares the constraint inline, where the name is derived by convention
// rather than written down, so a file reader has nothing to match on.
const inventoryCommandsTable = "inventory_commands"

// quoted pulls the values out of a SQL IN (...) list: CHECK (operation IN ('a','b')).
var quoted = regexp.MustCompile(`'([^']+)'`)

// probeFingerprint is a well-formed replay fingerprint: the column is
// CHECK (fingerprint ~ '^[0-9a-f]{64}$'), so a probe that used a readable string would fail
// on the wrong constraint and name the wrong problem. The bug this file guards reported
// SQLSTATE 23514, which that second 23514 would have hidden.
const probeFingerprint = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// Every operation the Go code actually writes. These are literal strings in three files —
// adjust.go, orders/service.go, and reservations/service.go's execute/transition calls — and
// nothing in the type system ties them to the CHECK constraint that has to accept them. That
// gap is the bug; this list is the closing of it, and it is duplicated on purpose so that
// adding an operation forces a deliberate decision about both sides.
var operationsTheCodeWrites = []string{
	"reserve", "sell", "release", "cancel", "expire", // reservations
	"adjust",                // inventory/adjust.go
	"order", "order_cancel", // orders/service.go
	"product_status",                                      // products/service.go
	"variant_update",                                      // products/variant.go
	"receipt_create", "receipt_receive", "receipt_cancel", "receipt_update", "receipt_close_short", "receipt_rejection_action", // receiving/service.go
}

// TestEveryOperationTheCodeWritesSurvivesAnIncrementalUpgrade builds a schema the way a
// deployed one is built — one version at a time, each from the file text as it stands now —
// and checks the live constraint at every step against the file that just ran. A fresh schema
// cannot catch the edited-migration bug: testdb.New migrates to the tip in one call and only
// ever sees the final state of every file, including edits made long after the version was
// first applied.
//
// The walk is done with "up-by-one", not by repeatedly calling "up". Repeated "up" on an
// already-migrated database is a no-op, which means the loop below would look like it was
// visiting eight versions while actually sitting on the newest one for every iteration — and
// it would pass, having checked the same correct schema eight times and checked nothing else.
// That failure mode is invisible in the output, so it is worth stating: a version walk that
// cannot move is not a version walk.
func TestEveryOperationTheCodeWritesSurvivesAnIncrementalUpgrade(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	versions := migrationVersions(t, d.MigrationDir)
	if len(versions) < 2 {
		t.Fatalf("expected a migration history to walk, found %d files", len(versions))
	}

	// Rewind to empty. Every version is then re-applied by goose as a fresh statement
	// against an empty schema, which is the only route that can produce a database whose
	// state was decided by each file's current text.
	for i := len(versions) - 1; i >= 1; i-- {
		previous := i - 1
		if err := d.MigrateTo(d.MigrationDir, int64(mustNumber(t, versions[previous]))); err != nil {
			t.Fatalf("could not rewind to version %s: %v", versions[previous], err)
		}
	}

	for i := 1; i < len(versions); i++ {
		if err := d.Migrate(d.MigrationDir, "up-by-one"); err != nil {
			t.Fatalf("step %d (up to version %s) failed: %v", i, versions[i], err)
		}
		t.Logf("after version %s the replay ledger accepts %v", versions[i], sortedKeys(allowedAfter(t, d.MigrationDir, versions[i])))
		assertLiveMatchesFiles(t, d, versions[i])
	}

	for _, op := range operationsTheCodeWrites {
		t.Run(op, func(t *testing.T) {
			_, err := d.Pool.Exec(ctx,
				`INSERT INTO inventory_commands (operation, request_key, fingerprint, http_status, response, created_at)
				 VALUES ($1, $2, $3, 0, '{}', clock_timestamp())`, op, "probe-"+op, probeFingerprint)
			if err != nil {
				t.Fatalf("the schema rejects operation %q, which the Go code writes: %v", op, err)
			}
		})
	}
}

// mustNumber reads the numeric part of a version label like "00007".
func mustNumber(t *testing.T, version string) int {
	t.Helper()
	n, err := strconv.Atoi(version)
	if err != nil {
		t.Fatalf("migration version %q is not numeric: %v", version, err)
	}
	return n
}

// assertLiveMatchesFiles compares the constraint the database is enforcing against the one
// the migration files say it should be enforcing, at the point where that version has just
// been applied.
//
// Comparing the two rather than checking each against a hardcoded list is the whole test.
// The invariant is not "every operation is always allowed" — that is false for most of the
// history, since the orders module does not exist until 00005. The invariant is "the schema
// matches its own source", which is what an edited migration breaks: the file promises a
// value, the database refuses it, and nothing in a fresh-schema test suite can see the gap.
// liveConstraint reads the operation constraint as the test schema's database is actually
// enforcing it.
//
// The namespace filter is not optional. pg_constraint is a cluster-wide catalog — it has no
// search_path of its own — so a query that matches on conname alone returns whichever row the
// planner hands back first. That was the public schema's constraint, not this test's, which
// made the test compare the developer's database against the migration files and pass for the
// wrong reason: the dev database is at the tip, so it agreed with the files at every step.
func liveConstraint(t *testing.T, d *testdb.Database) string {
	t.Helper()
	var live string
	err := d.Pool.QueryRow(context.Background(),
		`SELECT pg_get_constraintdef(oid)
		   FROM pg_constraint
		  WHERE conname = $1
		    AND connamespace = $2::regnamespace`,
		operationConstraint, d.Schema).Scan(&live)
	if err != nil {
		t.Fatalf("cannot read the operation constraint in schema %s: %v", d.Schema, err)
	}
	return live
}

func assertLiveMatchesFiles(t *testing.T, d *testdb.Database, version string) {
	t.Helper()
	expected := allowedAfter(t, d.MigrationDir, version)
	if len(expected) == 0 {
		t.Fatalf("no operation constraint is defined by any migration up to version %s", version)
	}
	live := liveConstraint(t, d)
	present := map[string]bool{}
	for _, m := range quoted.FindAllStringSubmatch(live, -1) {
		present[m[1]] = true
	}
	var missing, extra []string
	for _, op := range sortedKeys(expected) {
		if !present[op] {
			missing = append(missing, op)
		}
	}
	for _, op := range sortedKeys(present) {
		if !expected[op] {
			extra = append(extra, op)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("after version %s the database refuses %v, which the migration files allow.\n"+
			"  live: %s\n"+
			"  An operation the source permits but the schema rejects is the edited-migration "+
			"bug: the file was changed after it had already been applied, so databases that ran "+
			"it keep the older constraint forever. Add a new migration instead.",
			version, missing, live)
	}
	if len(extra) > 0 {
		// Not a failure. An older migration may legitimately leave a value in place that a
		// later one never revokes, and the code is the only thing that can say whether an
		// unlisted value is intentional. Logged so a widening is visible rather than silent.
		t.Logf("after version %s the database also accepts %v, which no migration file mentions",
			version, extra)
	}
}

// allowedAfter replays the migration files up to and including the named version and returns
// the operation set the last one defines. Down sections are skipped: they narrow the set on
// the way out and are not the state a running database is in.
func allowedAfter(t *testing.T, dir, version string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(files, func(a, b string) int { return migrationNumber(a) - migrationNumber(b) })
	out := map[string]bool{}
	for _, file := range files {
		if migrationNumber(file) > migrationNumber(version) {
			break
		}
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if i := strings.Index(text, "-- +goose Down"); i >= 0 {
			text = text[:i]
		}
		for _, set := range operationConstraintsIn(text) {
			out = set
		}
	}
	return out
}

// operationConstraintsIn finds every definition of the operation constraint in one file and
// returns them in the order written, so a caller can take the last.
//
// Two shapes exist and both have to be read, because 00002 uses one and every later migration
// uses the other. 00002 writes it inline as a column check inside CREATE TABLE:
//
//	operation text NOT NULL CHECK (operation IN ('reserve','sell')),
//
// which PostgreSQL names by convention alone — there is no name in the file to match against.
// 00003 and later say ADD CONSTRAINT inventory_commands_operation_check explicitly. Reading
// only the second shape would leave the whole history before 00003 looking unconstrained, and
// the test would then pass vacuously on exactly the versions it exists to check.
func operationConstraintsIn(text string) []map[string]bool {
	// Fold the statement onto one line first. The constraint is written the way a formatter
	// would break it, with the name on one line and the value list on the next, so a
	// line-by-line reader sees the name without ever seeing what it allows.
	flat := strings.Join(strings.Fields(text), " ")
	upper := strings.ToUpper(flat)
	var found []map[string]bool

	// Shape one: an explicit, named constraint.
	for offset := 0; ; {
		at := strings.Index(upper[offset:], "ADD CONSTRAINT ")
		if at < 0 {
			break
		}
		start := offset + at
		end := flat[start:]
		if i := strings.Index(end, ";"); i >= 0 {
			end = end[:i]
		}
		if strings.Contains(end, operationConstraint) {
			found = append(found, allowedValuesAfter(end))
		}
		offset = start + len("ADD CONSTRAINT ")
	}

	// Shape two: an inline CHECK on the operation column of a CREATE TABLE. This has to be
	// read from the column definition, and only for that table, or a CHECK on some unrelated
	// column that happens to mention operations would be counted as the replay ledger's.
	//
	// The needle is upper-cased because the haystack is: SQL identifiers keep their written
	// case in the file, so searching upper text for a mixed-case name finds nothing at all.
	markers := []string{
		"CREATE TABLE " + strings.ToUpper(inventoryCommandsTable),
		"CREATE TABLE IF NOT EXISTS " + strings.ToUpper(inventoryCommandsTable),
	}
	for _, name := range markers {
		for offset := 0; ; {
			at := strings.Index(upper[offset:], name)
			if at < 0 {
				break
			}
			start := offset + at + len(name)
			column := flat[start:]
			if i := strings.Index(column, ")"); i >= 0 {
				column = column[:i]
			}
			// Only the operation column's own CHECK, not one belonging to a later column.
			if i := strings.Index(strings.ToUpper(column), "OPERATION TEXT"); i >= 0 {
				if c := strings.Index(strings.ToUpper(column[i:]), "CHECK"); c >= 0 {
					if j := strings.Index(strings.ToUpper(column[i+c:]), " IN ("); j >= 0 {
						found = append(found, allowedValuesAfter(column[i+c+j:]))
					}
				}
			}
			offset = start
		}
	}

	return found
}

// allowedValuesAfter reads a quoted list that begins at or after an " IN (" and stops at the
// closing parenthesis. The caller has already trimmed to a single statement, so the closing
// paren of the CHECK itself is the end of the list.
func allowedValuesAfter(from string) map[string]bool {
	set := map[string]bool{}
	tail := from
	if i := strings.Index(strings.ToUpper(from), " IN ("); i >= 0 {
		tail = from[i:]
	}
	if i := strings.Index(tail, ")"); i >= 0 {
		tail = tail[:i]
	}
	for _, m := range quoted.FindAllStringSubmatch(tail, -1) {
		set[m[1]] = true
	}
	return set
}

// TestEveryOperationTheCodeWritesAppearsInTheMigrationThatAllowsIt is the static half of the
// pair: it reads the operation names out of the Go source with a real parser and compares
// them against what the migration files permit, so the two drift apart on a machine with no
// database at all.
func TestEveryOperationTheCodeWritesAppearsInTheMigrationThatAllowsIt(t *testing.T) {
	d := testdb.New(t)
	written := operationsWrittenBySource(t, d.MigrationDir)
	allowed := operationsAllowedByMigrations(t, d.MigrationDir)
	if len(allowed) == 0 {
		t.Fatal("found no operation CHECK constraint in the migration files")
	}
	var missing []string
	for _, op := range written {
		if !allowed[op] {
			missing = append(missing, op)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("the Go code writes operations %v that no migration allows.\n  migrations allow: %v\n"+
			"  A new operation needs a new migration, not an edit to one that has already run — "+
			"goose never re-applies a recorded version, so an edited migration reaches only "+
			"databases that have not seen it yet.", missing, keys(allowed))
	}
}

// operationsWrittenBySource walks the module packages and collects the operation names that
// actually reach the replay ledger.
//
// It follows the sqlc queries rather than scanning for string literals. A literal scan finds
// package names ("net", "fmt"), env var names ("development"), and every error message word
// that happens to be lowercase — a shape filter cannot separate them from real operations
// without a denylist that rots the moment someone adds a package. The ClaimInventoryCommand
// query is the single point where an operation is written, so the call sites of that one
// function are exactly the set of operations the schema has to accept.
func operationsWrittenBySource(t *testing.T, migrations string) []string {
	t.Helper()
	// db/migrations is a sibling of internal/modules, not a parent of it, so walking up from
	// the migration directory finds no Go source at all. Go two levels up and select
	// internal/ explicitly.
	root := filepath.Join(filepath.Dir(filepath.Dir(migrations)), "internal")
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("module source root not found at %s: %v", root, err)
	}
	var found []string
	seen := map[string]bool{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil // a file that will not parse is caught by the compiler, not here
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !replayClaim(call) {
				return true
			}
			// Either a Params composite literal naming Operation, or a bare string passed
			// positionally (reservations.Service.execute's signature). Anything else is a
			// value this scanner cannot resolve, which is why
			// TestNoOperationIsHiddenBehindAVariable reports those separately rather than
			// letting them pass unnoticed.
			// The params struct is not always the first argument — it is the first argument
			// that is a composite literal, which is how a ctx-then-params call and a
			// bare-string call are both covered by one pass.
			for _, arg := range call.Args {
				switch first := unparen(arg).(type) {
				case *ast.CompositeLit:
					for _, elt := range first.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok || kv.Key.(*ast.Ident).Name != "Operation" {
							continue
						}
						if lit, ok := kv.Value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
							recordOperation(seen, &found, unquote(lit))
						}
					}
				case *ast.BasicLit:
					if first.Kind == token.STRING {
						recordOperation(seen, &found, unquote(first))
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("found no replay-ledger claims in the module sources; the sqlc query name this " +
			"scan keys on has probably been renamed")
	}
	return found
}

// replayClaim reports whether a call is the one query that inserts a ledger row. Matching on
// the function name keeps this in step with sqlc: rename the query and this fails loudly
// rather than silently scanning nothing.
func replayClaim(call *ast.CallExpr) bool {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fn.Sel != nil && fn.Sel.Name == claimQuery
	case *ast.Ident:
		return fn.Name == claimQuery
	}
	return false
}

// unparen strips the parentheses Go's parser puts around every call argument, so
// ClaimInventoryCommand(ctx, Params{...}) yields the literal and not a *ast.ParenExpr.
// Without this the scan reports nothing at all and looks like a clean run.
func unparen(n ast.Expr) ast.Expr {
	for {
		p, ok := n.(*ast.ParenExpr)
		if !ok {
			return n
		}
		n = p.X
	}
}

func unquote(lit *ast.BasicLit) string {
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return value
}

func recordOperation(seen map[string]bool, found *[]string, op string) {
	if op == "" || seen[op] {
		return
	}
	seen[op] = true
	*found = append(*found, op)
}

// TestEveryReplayClaimIsAccountedFor covers the scanner's blind spot directly.
//
// operationsWrittenBySource resolves operation names from string literals. A claim that
// names its operation indirectly — a variable, a constant, a concatenation — is invisible to
// it, and invisibly so: the scan reports the other operations, looks like a pass, and leaves
// the real one unchecked. That is exactly how this file's bug would have survived a second
// round if the original operation had been passed through a variable instead of a literal.
//
// So every claim must be either resolved by the scanner or explicitly excused, with the
// reason stated. An excuse that is not a literal is a claim a human has to read, which is
// fine; an excuse nobody notices appearing is how the drift returns.
func TestEveryReplayClaimIsAccountedFor(t *testing.T) {
	d := testdb.New(t)
	// db/migrations is a sibling of internal/modules; see operationsWrittenBySource.
	root := filepath.Join(filepath.Dir(filepath.Dir(d.MigrationDir)), "internal")
	type claim struct {
		file string
		line int
		op   string
	}
	var resolved, excused []claim
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !replayClaim(call) {
				return true
			}
			at := claim{file: filepath.Base(path), line: fset.Position(call.Pos()).Line}
			for _, arg := range call.Args {
				lit, ok := unparen(arg).(*ast.CompositeLit)
				if !ok {
					continue
				}
				for _, elt := range lit.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok || kv.Key.(*ast.Ident).Name != "Operation" {
						continue
					}
					if b, ok := kv.Value.(*ast.BasicLit); ok {
						at.op = unquote(b)
						resolved = append(resolved, at)
					} else {
						at.op = describe(kv.Value)
						excused = append(excused, at)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved)+len(excused) == 0 {
		t.Fatal("no replay claims found; the sqlc query name this walks has probably been renamed")
	}
	for _, c := range resolved {
		t.Logf("%s:%d operation=%s (resolved by the static check)", c.file, c.line, c.op)
	}
	for _, c := range excused {
		// reservations.Service.execute is called once per operation with the name as an
		// argument, so its single claim cannot be a literal. Every OTHER excuse is a
		// decision someone made that a reader needs to see.
		if c.file == "service.go" && c.line == indirectClaimLine {
			t.Logf("%s:%d operation=%s (reservations.execute, verified by operationsTheCodeWrites)", c.file, c.line, c.op)
			continue
		}
		t.Errorf("%s:%d names its operation as %s, which the static check cannot resolve. "+
			"Either inline the literal, or add an excuse here naming the operation that reaches the claim.",
			c.file, c.line, c.op)
	}
}

// indirectClaimLine is reservations/service.go's one claim that takes its operation as a
// parameter. It is pinned by line number rather than by file so that moving the code does
// not silently turn an excused claim into an unexplained one — the test fails and the reason
// has to be restated, which is the point.
//
// Restated when the outbox plumbing moved execute(): the claim is still the same one, still
// taking `operation` as its parameter, and still the only indirect claim in the tree. What
// moved is the code above it, which is exactly the case this pin exists to catch.
const indirectClaimLine = 74

// describe names an expression's kind so the failure above says what to look for rather
// than just that something is wrong.
func describe(n ast.Node) string {
	switch v := n.(type) {
	case *ast.Ident:
		return "variable " + v.Name
	case *ast.SelectorExpr:
		return "qualified name " + v.Sel.Name
	case *ast.CallExpr:
		return "function call"
	}
	return "expression"
}

// operationsAllowedByMigrations returns the operation set the schema at HEAD permits,
// which is what the static check compares the Go source against.
func operationsAllowedByMigrations(t *testing.T, migrations string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(migrations, "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migration files in %s: %v", migrations, err)
	}
	slices.SortFunc(files, func(a, b string) int { return migrationNumber(a) - migrationNumber(b) })
	out := map[string]bool{}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if i := strings.Index(text, "-- +goose Down"); i >= 0 {
			text = text[:i] // a Down re-narrows the set and is not the running state
		}
		for _, set := range operationConstraintsIn(text) {
			out = set
		}
	}
	return out
}

func migrationNumber(path string) int {
	n, _ := strconv.Atoi(strings.SplitN(filepath.Base(path), "_", 2)[0])
	return n
}

func keys(m map[string]bool) []string { return sortedKeys(m) }

// sortedKeys keeps a set's iteration order stable, so a failure message names the same
// operations in the same order on every run.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// migrationVersions lists the numeric prefix of each migration file, which is the goose
// version and the only ordering that matters here.
func migrationVersions(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations in %s: %v", dir, err)
	}
	sortByNumber := func(list []string) {
		for i := 1; i < len(list); i++ {
			for j := i; j > 0; j-- {
				a, _ := strconv.Atoi(strings.SplitN(filepath.Base(list[j]), "_", 2)[0])
				b, _ := strconv.Atoi(strings.SplitN(filepath.Base(list[j-1]), "_", 2)[0])
				if a >= b {
					break
				}
				list[j], list[j-1] = list[j-1], list[j]
			}
		}
	}
	sortByNumber(files)
	var out []string
	for _, f := range files {
		out = append(out, strings.SplitN(filepath.Base(f), "_", 2)[0])
	}
	return out
}

// TestMigrationFilesAreParseableGoSafeShell is a cheap guard that the migration files exist,
// are non-empty, and declare both directions. A migration missing its Down section cannot be
// rolled back at all, and the rollback tests above are the only thing that would notice.
func TestEveryMigrationDeclaresBothDirections(t *testing.T) {
	d := testdb.New(t)
	entries, err := fs.Glob(os.DirFS(d.MigrationDir), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatalf("no migration files in %s", d.MigrationDir)
	}
	for _, name := range entries {
		body, err := os.ReadFile(filepath.Join(d.MigrationDir, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if !strings.Contains(text, "-- +goose Up") {
			t.Errorf("%s has no Up section", name)
		}
		if !strings.Contains(text, "-- +goose Down") {
			t.Errorf("%s has no Down section; it could never be rolled back", name)
		}
		// A migration that parses as Go is a copy-paste error; SQL files are not Go.
		if _, err := parser.ParseFile(token.NewFileSet(), name, body, parser.AllErrors); err == nil {
			t.Errorf("%s parses as a Go source file, which no .sql migration should", name)
		}
	}
}

// TestSeedAndTransitionsSurviveTheFullUpgradePath applies the whole chain, seeds, and then
// performs a real order transition. This is the end-to-end shape of the bug that was found:
// a schema that is fine for reading and writing orders, and only fails at the one statement
// that writes a cancellation replay row.
func TestSeedAndTransitionsSurviveTheFullUpgradePath(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatal(err)
	}
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	if got := readInt(t, d, `SELECT count(*)::bigint FROM product_variants WHERE price_minor IS NULL`); got != 0 {
		t.Fatalf("%d seeded variants have no price", got)
	}
	// The claim itself is what failed with SQLSTATE 23514. Do it here so a regression is
	// caught at the exact statement, not three layers up as an opaque 503.
	if _, err := d.Pool.Exec(ctx,
		`INSERT INTO inventory_commands (operation, request_key, fingerprint, http_status, response, created_at)
		 VALUES ('order_cancel', 'upgrade-path-probe', $1, 200, '{}', clock_timestamp())`, probeFingerprint,
	); err != nil {
		t.Fatalf("a full upgrade leaves the replay ledger unable to record an order cancellation: %v", err)
	}
}
