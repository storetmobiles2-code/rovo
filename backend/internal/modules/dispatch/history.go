package dispatch

import (
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// historyPageSize is how many finished deliveries one history page holds.
const historyPageSize = 20

// HistoryItem is one finished delivery in the rider's history.
type HistoryItem struct {
	ID             uuid.UUID    `json:"id"`
	OrderCode      string       `json:"orderCode"`
	Status         string       `json:"status"`
	RestaurantName string       `json:"restaurantName"`
	DropPinCode    string       `json:"dropPinCode"`
	DistanceM      int          `json:"distanceM"`
	CodCollected   *money.Money `json:"codCollected"`
	AssignedAt     *time.Time   `json:"assignedAt"`
	FinishedAt     time.Time    `json:"finishedAt"`
}

// HistorySummary counts the rider's delivered orders today and this week (Monday to now, IST)
// and the cash they collected today.
type HistorySummary struct {
	TodayDeliveries int         `json:"todayDeliveries"`
	WeekDeliveries  int         `json:"weekDeliveries"`
	TodayCash       money.Money `json:"todayCash"`
}

// HistoryPage is a page of the rider's finished deliveries, newest first.
type HistoryPage struct {
	Items      []HistoryItem  `json:"items"`
	NextCursor *string        `json:"nextCursor"`
	Summary    HistorySummary `json:"summary"`
}

// historyCursor is the position after the last item of a page: its finish time and id. A rider
// only ever reads their own deliveries, so the cursor needs no signature.
type historyCursor struct {
	at time.Time
	id uuid.UUID
}

func encodeHistoryCursor(c historyCursor) *string {
	s := base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(c.at.UnixMicro(), 10) + "_" + c.id.String()))
	return &s
}

func decodeHistoryCursor(s string) (*historyCursor, error) {
	if s == "" {
		return nil, nil
	}
	bad := apperr.BadRequest(apperr.CodeInvalidCursor, "Cursor is not valid.")
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, bad
	}
	ts, id, ok := strings.Cut(string(raw), "_")
	if !ok {
		return nil, bad
	}
	micros, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, bad
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, bad
	}
	return &historyCursor{at: time.UnixMicro(micros).UTC(), id: uid}, nil
}

// History returns the rider's finished deliveries (delivered, failed or cancelled while they
// held it), newest first, with today's and this week's counts. A suspended rider can still read
// it.
func (s *service) History(ctx context.Context, userID uuid.UUID, cursor string) (HistoryPage, error) {
	after, err := decodeHistoryCursor(cursor)
	if err != nil {
		return HistoryPage{}, err
	}
	r, err := s.riderOf(ctx, s.deps.Pool, userID)
	if err != nil {
		return HistoryPage{}, err
	}
	page := HistoryPage{Items: []HistoryItem{}, Summary: HistorySummary{TodayCash: money.INR(0)}}

	var afterAt *time.Time
	var afterID *uuid.UUID
	if after != nil {
		afterAt, afterID = &after.at, &after.id
	}
	rows, err := s.deps.Pool.Query(ctx, `SELECT d.id, o.code, d.status, coalesce(o.restaurant_snapshot->>'name', ''),
		  coalesce(o.delivery_address_snapshot->>'pinCode', ''), d.est_road_distance_m, d.cod_collected_paise,
		  d.assigned_at, coalesce(d.delivered_at, d.failed_at, d.cancelled_at, d.updated_at) AS finished
		FROM deliveries d JOIN orders o ON o.id = d.order_id
		WHERE d.rider_id = $1 AND d.status IN ('DELIVERED','FAILED','CANCELLED')
		  AND ($2::timestamptz IS NULL OR (coalesce(d.delivered_at, d.failed_at, d.cancelled_at, d.updated_at), d.id) < ($2, $3::uuid))
		ORDER BY finished DESC, d.id DESC LIMIT $4`, r.ID, afterAt, afterID, historyPageSize+1)
	if err != nil {
		return HistoryPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			it  HistoryItem
			cod *int64
		)
		if err := rows.Scan(&it.ID, &it.OrderCode, &it.Status, &it.RestaurantName, &it.DropPinCode, &it.DistanceM,
			&cod, &it.AssignedAt, &it.FinishedAt); err != nil {
			return HistoryPage{}, err
		}
		if cod != nil && *cod > 0 {
			m := money.INR(money.Paise(*cod))
			it.CodCollected = &m
		}
		page.Items = append(page.Items, it)
	}
	if err := rows.Err(); err != nil {
		return HistoryPage{}, err
	}
	if len(page.Items) > historyPageSize {
		page.Items = page.Items[:historyPageSize]
		last := page.Items[historyPageSize-1]
		page.NextCursor = encodeHistoryCursor(historyCursor{at: last.FinishedAt, id: last.ID})
	}

	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return HistoryPage{}, err
	}
	now := s.deps.Clock.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	week := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7)) // back to Monday
	var cash int64
	if err := s.deps.Pool.QueryRow(ctx, `SELECT
		  count(*) FILTER (WHERE delivered_at >= $2)::int, count(*) FILTER (WHERE delivered_at >= $3)::int,
		  COALESCE(SUM(cod_collected_paise) FILTER (WHERE delivered_at >= $2), 0)::bigint
		FROM deliveries WHERE rider_id = $1 AND status = 'DELIVERED' AND delivered_at >= $3`,
		r.ID, today, week).Scan(&page.Summary.TodayDeliveries, &page.Summary.WeekDeliveries, &cash); err != nil {
		return HistoryPage{}, err
	}
	page.Summary.TodayCash = money.INR(money.Paise(cash))
	return page, nil
}

func (s *service) handleHistory(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	page, err := s.History(r.Context(), userID, r.URL.Query().Get("cursor"))
	respond(w, r, http.StatusOK, page, 0, err)
}
