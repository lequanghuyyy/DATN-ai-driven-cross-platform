package orders

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"
)

// Export writes all rows matching the current server-side filters in stable order. A
// nonempty ids list changes the scope to those selected orders, still intersected with
// active filters. The database cursor is streamed directly to the CSV writer.
func (s *Service) Export(ctx context.Context, page ListParams, ids []string, dst io.Writer) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	q := strings.TrimSpace(page.Query)
	q = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	var status, channel, fulfillment any
	if page.Status != "" {
		status = page.Status
	}
	if page.Channel != "" {
		channel = page.Channel
	}
	if page.Fulfillment != "" {
		fulfillment = page.Fulfillment
	}
	rows, err := s.pool.Query(ctx, `SELECT o.reference, COALESCE(o.external_id,''), o.channel_code, o.customer_name,
o.status, o.payment_status, o.fulfillment_status, o.item_count, o.total_minor, o.currency,
o.placed_at, o.updated_at, COALESCE(o.cancelled_reason,'')
FROM orders o
WHERE ($1::text IS NULL OR o.status=$1)
  AND ($2::text IS NULL OR o.channel_code=$2)
  AND ($3::text IS NULL OR o.fulfillment_status=$3)
  AND ($4::timestamptz IS NULL OR o.placed_at >= $4)
  AND ($5::timestamptz IS NULL OR o.placed_at < $5)
  AND ($6::text = '' OR o.reference ILIKE '%'||$6||'%' ESCAPE E'\\' OR COALESCE(o.external_id,'') ILIKE '%'||$6||'%' ESCAPE E'\\' OR COALESCE(o.customer_name,'') ILIKE '%'||$6||'%' ESCAPE E'\\' OR COALESCE(o.customer_phone,'') ILIKE '%'||$6||'%' ESCAPE E'\\')
  AND (COALESCE(cardinality($7::uuid[]),0) = 0 OR o.id = ANY($7::uuid[]))
ORDER BY o.placed_at DESC, o.id DESC`, status, channel, fulfillment, page.PlacedFrom, page.PlacedTo, q, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	if _, err := io.WriteString(dst, "\ufeff"); err != nil {
		return err
	}
	cw := csv.NewWriter(dst)
	if err := cw.Write([]string{"order_reference", "external_order_id", "channel", "customer_name", "order_status", "payment_status", "fulfillment_status", "item_count", "total_minor", "currency", "placed_at", "updated_at", "cancelled_reason"}); err != nil {
		return err
	}
	for rows.Next() {
		var reference, externalID, channelCode, status, payment, fulfillmentStatus, currency, cancelledReason string
		var customer *string
		var itemCount int32
		var total int64
		var placedAt, updatedAt time.Time
		if err := rows.Scan(&reference, &externalID, &channelCode, &customer, &status, &payment, &fulfillmentStatus, &itemCount, &total, &currency, &placedAt, &updatedAt, &cancelledReason); err != nil {
			return err
		}
		customerName := ""
		if customer != nil {
			customerName = csvSafe(*customer)
		}
		if err := cw.Write([]string{csvSafe(reference), csvSafe(externalID), csvSafe(channelCode), customerName, csvSafe(status), csvSafe(payment), csvSafe(fulfillmentStatus), fmt.Sprint(itemCount), fmt.Sprint(total), currency, placedAt.Format(time.RFC3339Nano), updatedAt.Format(time.RFC3339Nano), csvSafe(cancelledReason)}); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

var _ interface {
	Export(context.Context, ListParams, []string, io.Writer) error
} = (*Service)(nil)

// csvSafe makes spreadsheet formulas inert while csv.Writer handles structural quoting.
func csvSafe(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}
