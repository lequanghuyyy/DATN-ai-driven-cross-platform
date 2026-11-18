package orders

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

const (
	orderAttachmentMaxBytes = 10 << 20
	orderAttachmentMaxCount = 20
)

type InternalNote struct {
	ID              string    `json:"id"`
	OrderID         string    `json:"order_id"`
	Body            string    `json:"body"`
	IsAttention     bool      `json:"is_attention"`
	CreatedByUserID string    `json:"created_by_user_id,omitempty"`
	CreatedByEmail  string    `json:"created_by_email"`
	CreatedAt       time.Time `json:"created_at"`
}

type InternalNoteCreateRequest struct {
	Body        string `json:"body"`
	IsAttention bool   `json:"is_attention,omitempty"`
}

type OrderAttachment struct {
	ID              string    `json:"id"`
	OrderID         string    `json:"order_id"`
	FileName        string    `json:"file_name"`
	MIMEType        string    `json:"mime_type"`
	ByteSize        int       `json:"byte_size"`
	SHA256          string    `json:"sha256"`
	Description     string    `json:"description"`
	UploadedByEmail string    `json:"uploaded_by_email"`
	CreatedAt       time.Time `json:"created_at"`
}

type OrderAttachmentEvent struct {
	ID         int64     `json:"id"`
	Action     string    `json:"action"`
	FileName   string    `json:"file_name"`
	ActorEmail string    `json:"actor_email"`
	CreatedAt  time.Time `json:"created_at"`
}

type OrderAttachments struct {
	Attachments []OrderAttachment      `json:"attachments"`
	Events      []OrderAttachmentEvent `json:"events"`
}

type OrderAttachmentContent struct {
	Attachment OrderAttachment
	Bytes      []byte
}

type OperationalRecordManager interface {
	ListInternalNotes(context.Context, string) ([]InternalNote, error)
	CreateInternalNote(context.Context, string, InternalNoteCreateRequest) (InternalNote, error)
	ListOrderAttachments(context.Context, string) (OrderAttachments, error)
	UploadOrderAttachment(context.Context, string, string, string, []byte) (OrderAttachment, error)
	GetOrderAttachmentContent(context.Context, string, string) (OrderAttachmentContent, error)
	DeleteOrderAttachment(context.Context, string, string) error
}

func (s *Service) ListInternalNotes(ctx context.Context, orderID string) ([]InternalNote, error) {
	if s == nil || s.pool == nil {
		return nil, ErrUnavailable
	}
	if !validUUID(orderID) {
		return nil, ErrValidation
	}
	if _, err := s.Get(ctx, orderID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,order_id::text,body,is_attention,
created_by_user_id::text,created_by_email,created_at
FROM order_internal_notes WHERE order_id=$1::uuid ORDER BY created_at DESC,id DESC LIMIT 200`, strings.ToLower(orderID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := make([]InternalNote, 0, 16)
	for rows.Next() {
		var note InternalNote
		if err := rows.Scan(&note.ID, &note.OrderID, &note.Body, &note.IsAttention, &note.CreatedByUserID, &note.CreatedByEmail, &note.CreatedAt); err != nil {
			return nil, err
		}
		note.CreatedAt = note.CreatedAt.UTC()
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

func (s *Service) CreateInternalNote(ctx context.Context, orderID string, input InternalNoteCreateRequest) (InternalNote, error) {
	if s == nil || s.pool == nil {
		return InternalNote{}, ErrUnavailable
	}
	if !validUUID(orderID) {
		return InternalNote{}, ErrValidation
	}
	actor, err := actorFrom(ctx)
	if err != nil {
		return InternalNote{}, err
	}
	body := strings.TrimSpace(input.Body)
	if body == "" || strings.ContainsRune(body, 0) || !utf8.ValidString(body) || utf8.RuneCountInString(body) > 2000 {
		return InternalNote{}, ErrValidation
	}
	var note InternalNote
	err = s.pool.QueryRow(ctx, `INSERT INTO order_internal_notes(order_id,body,is_attention,created_by_user_id,created_by_email)
SELECT o.id,$2,$3,$4::uuid,$5 FROM orders o WHERE o.id=$1::uuid
RETURNING id::text,order_id::text,body,is_attention,created_by_user_id::text,created_by_email,created_at`,
		strings.ToLower(orderID), body, input.IsAttention, strings.ToLower(actor.ID), actor.Email).
		Scan(&note.ID, &note.OrderID, &note.Body, &note.IsAttention, &note.CreatedByUserID, &note.CreatedByEmail, &note.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return InternalNote{}, ErrNotFound
	}
	if err != nil {
		return InternalNote{}, err
	}
	note.CreatedAt = note.CreatedAt.UTC()
	return note, nil
}

func sanitizeOrderFileName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = filepath.Base(name)
	name = strings.TrimSpace(name)
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." {
		name = "attachment"
	}
	if utf8.RuneCountInString(name) > 255 {
		name = string([]rune(name)[:255])
	}
	return name
}

func orderAttachmentMIME(data []byte, name string) (string, error) {
	if len(data) == 0 {
		return "", ErrValidation
	}
	var detected string
	switch {
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		detected = "image/jpeg"
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		detected = "image/png"
	case len(data) >= 5 && string(data[:5]) == "%PDF-":
		detected = "application/pdf"
	default:
		return "", ErrUnsupportedAttachment
	}
	ext := strings.ToLower(filepath.Ext(name))
	validExt := (detected == "application/pdf" && ext == ".pdf") ||
		(detected == "image/jpeg" && (ext == ".jpg" || ext == ".jpeg")) ||
		(detected == "image/png" && ext == ".png")
	if !validExt {
		return "", fmt.Errorf("%w: file extension does not match contents", ErrValidation)
	}
	if detected != "application/pdf" {
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 40_000_000 {
			return "", fmt.Errorf("%w: invalid or oversized image", ErrValidation)
		}
	}
	return detected, nil
}

func (s *Service) UploadOrderAttachment(ctx context.Context, orderID, fileName, description string, data []byte) (OrderAttachment, error) {
	if s == nil || s.pool == nil {
		return OrderAttachment{}, ErrUnavailable
	}
	if !validUUID(orderID) {
		return OrderAttachment{}, ErrValidation
	}
	if len(data) > orderAttachmentMaxBytes {
		return OrderAttachment{}, fmt.Errorf("%w: attachment exceeds 10 MB", ErrValidation)
	}
	actor, err := actorFrom(ctx)
	if err != nil {
		return OrderAttachment{}, err
	}
	cleanName := sanitizeOrderFileName(fileName)
	mimeType, err := orderAttachmentMIME(data, cleanName)
	if err != nil {
		return OrderAttachment{}, err
	}
	description = strings.TrimSpace(description)
	if strings.ContainsRune(description, 0) || !utf8.ValidString(description) || utf8.RuneCountInString(description) > 500 {
		return OrderAttachment{}, ErrValidation
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return OrderAttachment{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var exists string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM orders WHERE id=$1::uuid FOR UPDATE`, strings.ToLower(orderID)).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return OrderAttachment{}, ErrNotFound
	} else if err != nil {
		return OrderAttachment{}, err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM order_attachments WHERE order_id=$1::uuid AND deleted_at IS NULL`, strings.ToLower(orderID)).Scan(&count); err != nil {
		return OrderAttachment{}, err
	}
	if count >= orderAttachmentMaxCount {
		return OrderAttachment{}, ErrStateConflict
	}
	var item OrderAttachment
	err = tx.QueryRow(ctx, `INSERT INTO order_attachments(order_id,file_name,mime_type,byte_size,sha256,file_data,description,uploaded_by_user_id,uploaded_by_email)
VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8::uuid,$9)
RETURNING id::text,order_id::text,file_name,mime_type,byte_size,sha256,description,uploaded_by_email,created_at`,
		strings.ToLower(orderID), cleanName, mimeType, len(data), hash, data, description, strings.ToLower(actor.ID), actor.Email).
		Scan(&item.ID, &item.OrderID, &item.FileName, &item.MIMEType, &item.ByteSize, &item.SHA256, &item.Description, &item.UploadedByEmail, &item.CreatedAt)
	if err != nil {
		return OrderAttachment{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO order_attachment_events(attachment_id,order_id,action,file_name,actor_user_id,actor_email)
VALUES($1::uuid,$2::uuid,'uploaded',$3,$4::uuid,$5)`, item.ID, item.OrderID, item.FileName, strings.ToLower(actor.ID), actor.Email); err != nil {
		return OrderAttachment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return OrderAttachment{}, err
	}
	item.CreatedAt = item.CreatedAt.UTC()
	return item, nil
}

func (s *Service) ListOrderAttachments(ctx context.Context, orderID string) (OrderAttachments, error) {
	if s == nil || s.pool == nil {
		return OrderAttachments{}, ErrUnavailable
	}
	if !validUUID(orderID) {
		return OrderAttachments{}, ErrValidation
	}
	if _, err := s.Get(ctx, orderID); err != nil {
		return OrderAttachments{}, err
	}
	out := OrderAttachments{Attachments: make([]OrderAttachment, 0), Events: make([]OrderAttachmentEvent, 0)}
	rows, err := s.pool.Query(ctx, `SELECT id::text,order_id::text,file_name,mime_type,byte_size,sha256,description,uploaded_by_email,created_at
FROM order_attachments WHERE order_id=$1::uuid AND deleted_at IS NULL ORDER BY created_at DESC,id DESC`, strings.ToLower(orderID))
	if err != nil {
		return OrderAttachments{}, err
	}
	for rows.Next() {
		var item OrderAttachment
		if err := rows.Scan(&item.ID, &item.OrderID, &item.FileName, &item.MIMEType, &item.ByteSize, &item.SHA256, &item.Description, &item.UploadedByEmail, &item.CreatedAt); err != nil {
			rows.Close()
			return OrderAttachments{}, err
		}
		item.CreatedAt = item.CreatedAt.UTC()
		out.Attachments = append(out.Attachments, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return OrderAttachments{}, err
	}
	rows.Close()
	events, err := s.pool.Query(ctx, `SELECT id,action,file_name,actor_email,created_at
FROM order_attachment_events WHERE order_id=$1::uuid ORDER BY created_at DESC,id DESC LIMIT 200`, strings.ToLower(orderID))
	if err != nil {
		return OrderAttachments{}, err
	}
	defer events.Close()
	for events.Next() {
		var event OrderAttachmentEvent
		if err := events.Scan(&event.ID, &event.Action, &event.FileName, &event.ActorEmail, &event.CreatedAt); err != nil {
			return OrderAttachments{}, err
		}
		event.CreatedAt = event.CreatedAt.UTC()
		out.Events = append(out.Events, event)
	}
	return out, events.Err()
}

func (s *Service) GetOrderAttachmentContent(ctx context.Context, orderID, attachmentID string) (OrderAttachmentContent, error) {
	if s == nil || s.pool == nil {
		return OrderAttachmentContent{}, ErrUnavailable
	}
	if !validUUID(orderID) || !validUUID(attachmentID) {
		return OrderAttachmentContent{}, ErrNotFound
	}
	var item OrderAttachmentContent
	err := s.pool.QueryRow(ctx, `SELECT id::text,order_id::text,file_name,mime_type,byte_size,sha256,description,uploaded_by_email,created_at,file_data
FROM order_attachments WHERE id=$1::uuid AND order_id=$2::uuid AND deleted_at IS NULL`, strings.ToLower(attachmentID), strings.ToLower(orderID)).
		Scan(&item.Attachment.ID, &item.Attachment.OrderID, &item.Attachment.FileName, &item.Attachment.MIMEType, &item.Attachment.ByteSize, &item.Attachment.SHA256, &item.Attachment.Description, &item.Attachment.UploadedByEmail, &item.Attachment.CreatedAt, &item.Bytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderAttachmentContent{}, ErrNotFound
	}
	if err != nil {
		return OrderAttachmentContent{}, err
	}
	item.Attachment.CreatedAt = item.Attachment.CreatedAt.UTC()
	return item, nil
}

func (s *Service) DeleteOrderAttachment(ctx context.Context, orderID, attachmentID string) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	if !validUUID(orderID) || !validUUID(attachmentID) {
		return ErrNotFound
	}
	actor, err := actorFrom(ctx)
	if err != nil {
		return err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var fileName string
	err = tx.QueryRow(ctx, `SELECT file_name FROM order_attachments WHERE id=$1::uuid AND order_id=$2::uuid AND deleted_at IS NULL FOR UPDATE`, strings.ToLower(attachmentID), strings.ToLower(orderID)).Scan(&fileName)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE order_attachments SET deleted_at=clock_timestamp(),deleted_by_user_id=$3::uuid,deleted_by_email=$4 WHERE id=$1::uuid AND order_id=$2::uuid`, strings.ToLower(attachmentID), strings.ToLower(orderID), strings.ToLower(actor.ID), actor.Email); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO order_attachment_events(attachment_id,order_id,action,file_name,actor_user_id,actor_email)
VALUES($1::uuid,$2::uuid,'removed',$3,$4::uuid,$5)`, strings.ToLower(attachmentID), strings.ToLower(orderID), fileName, strings.ToLower(actor.ID), actor.Email); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h Handler) ListInternalNotes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.OperationalRecords == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order notes are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	items, err := h.OperationalRecords.ListInternalNotes(ctx, chi.URLParam(r, "orderId"))
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid order id")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "Order was not found")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order notes could not be loaded")
	default:
		_ = httpjson.Encode(w, items)
	}
}

func (h Handler) CreateInternalNote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input InternalNoteCreateRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"body": true, "is_attention": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	if h.OperationalRecords == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order notes are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	item, err := h.OperationalRecords.CreateInternalNote(ctx, chi.URLParam(r, "orderId"), input)
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Note must contain 1 to 2000 characters")
	case errors.Is(err, ErrUnauthorized):
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authenticated staff member required")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "Order was not found")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Note could not be saved")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = httpjson.Encode(w, item)
	}
}

func (h Handler) ListOrderAttachments(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.OperationalRecords == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order attachments are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	items, err := h.OperationalRecords.ListOrderAttachments(ctx, chi.URLParam(r, "orderId"))
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid order id")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "Order was not found")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order attachments could not be loaded")
	default:
		_ = httpjson.Encode(w, items)
	}
}

func (h Handler) UploadOrderAttachment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.OperationalRecords == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order attachments are unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, orderAttachmentMaxBytes+(1<<20))
	if err := r.ParseMultipartForm(orderAttachmentMaxBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpjson.WriteError(w, 413, "FILE_TOO_LARGE", "Attachment exceeds 10 MB limit")
		} else {
			httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid multipart upload")
		}
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "File field is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, orderAttachmentMaxBytes+1))
	if err != nil {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Unable to read uploaded file")
		return
	}
	if len(data) > orderAttachmentMaxBytes {
		httpjson.WriteError(w, 413, "FILE_TOO_LARGE", "Attachment exceeds 10 MB limit")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	item, err := h.OperationalRecords.UploadOrderAttachment(ctx, chi.URLParam(r, "orderId"), header.Filename, r.FormValue("description"), data)
	switch {
	case errors.Is(err, ErrUnsupportedAttachment):
		httpjson.WriteError(w, 415, "UNSUPPORTED_MEDIA_TYPE", "Only valid PDF, JPEG, and PNG files are supported")
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Use a valid PDF, JPEG, or PNG file with a matching extension; description is limited to 500 characters")
	case errors.Is(err, ErrUnauthorized):
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authenticated staff member required")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "Order was not found")
	case errors.Is(err, ErrStateConflict):
		httpjson.WriteError(w, 409, "ATTACHMENT_LIMIT_REACHED", "An order can have at most 20 active attachments")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Attachment could not be stored")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = httpjson.Encode(w, item)
	}
}

func (h Handler) GetOrderAttachmentContent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	if h.OperationalRecords == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order attachments are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	item, err := h.OperationalRecords.GetOrderAttachmentContent(ctx, chi.URLParam(r, "orderId"), chi.URLParam(r, "attachmentId"))
	if errors.Is(err, ErrNotFound) {
		httpjson.WriteError(w, 404, "NOT_FOUND", "Attachment was not found")
		return
	}
	if err != nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Attachment could not be loaded")
		return
	}
	mode := "inline"
	if r.URL.Query().Get("download") == "1" {
		mode = "attachment"
	}
	contentDisposition := mime.FormatMediaType(mode, map[string]string{"filename": item.Attachment.FileName})
	w.Header().Set("Content-Type", item.Attachment.MIMEType)
	w.Header().Set("Content-Disposition", contentDisposition)
	w.Header().Set("Content-Length", fmt.Sprint(len(item.Bytes)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(item.Bytes)
}

func (h Handler) DeleteOrderAttachment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.OperationalRecords == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order attachments are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	err := h.OperationalRecords.DeleteOrderAttachment(ctx, chi.URLParam(r, "orderId"), chi.URLParam(r, "attachmentId"))
	switch {
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "NOT_FOUND", "Attachment was not found")
	case errors.Is(err, ErrUnauthorized):
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authenticated admin required")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Attachment could not be removed")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
