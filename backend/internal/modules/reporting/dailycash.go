package reporting

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// reportRoles may read the daily cash report (doc 34 §1: ops run the day, finance pays out).
var reportRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps, auth.RoleAdminFinance}

// DailyCash is one city's cash-on-delivery day: what was ordered and delivered, the cash each
// rider took and handed in, and what each restaurant is owed: for its delivered orders, and for food
// it made that was never delivered. Until the
// ledger ships (M4) restaurants are paid by hand each week from it (doc 34 §1).
type DailyCash struct {
	CityID      uuid.UUID          `json:"cityId"`
	Date        string             `json:"date"`
	Timezone    string             `json:"timezone"`
	GeneratedAt time.Time          `json:"generatedAt"`
	Orders      DailyOrders        `json:"orders"`
	Riders      []RiderCashDay     `json:"riders"`
	Restaurants []RestaurantOweDay `json:"restaurants"`
	Totals      DailyTotals        `json:"totals"`
}

// DailyOrders counts the day's orders.
type DailyOrders struct {
	Placed         int         `json:"placed"`
	Delivered      int         `json:"delivered"`
	Cancelled      int         `json:"cancelled"`
	DeliveredValue money.Money `json:"deliveredValue"`
}

// RiderCashDay is one rider's cash for the day. CashInHand is the balance now, not at day end.
type RiderCashDay struct {
	RiderID      uuid.UUID   `json:"riderId"`
	Name         string      `json:"name"`
	Deliveries   int         `json:"deliveries"`
	CodCollected money.Money `json:"codCollected"`
	HandedIn     money.Money `json:"handedIn"`
	CashInHand   money.Money `json:"cashInHand"`
}

// RestaurantOweDay is what one restaurant is owed for the day's delivered orders: food value
// (items and packaging less the restaurant's own discount) less commission. Compensation is what it
// is owed for orders that ended that day without a delivery after the food was made, as decided when
// they were closed (doc 13 §6.2); FoodValue and Commission cover delivered orders only, so
// Owed = FoodValue - Commission + Compensation.
type RestaurantOweDay struct {
	RestaurantID uuid.UUID   `json:"restaurantId"`
	Name         string      `json:"name"`
	Delivered    int         `json:"delivered"`
	FoodValue    money.Money `json:"foodValue"`
	Commission   money.Money `json:"commission"`
	Compensated  int         `json:"compensated"`
	Compensation money.Money `json:"compensation"`
	Owed         money.Money `json:"owed"`
}

// DailyTotals sums the day.
type DailyTotals struct {
	CodCollected      money.Money `json:"codCollected"`
	HandedIn          money.Money `json:"handedIn"`
	OwedToRestaurants money.Money `json:"owedToRestaurants"`
	Commission        money.Money `json:"commission"`
	Compensation      money.Money `json:"compensation"`
}

// DailyCash builds the report for cityID on date (YYYY-MM-DD in the city's timezone; empty is
// today there).
func (s *service) DailyCash(ctx context.Context, p *auth.Principal, cityID uuid.UUID, date string) (DailyCash, error) {
	if p == nil || p.Audience != auth.AudienceAdmin || !p.HasRole(reportRoles...) {
		return DailyCash{}, apperr.Forbidden(apperr.CodeForbidden, "You cannot view cash reports.")
	}
	if len(p.CityScopes) > 0 && !p.InCityScope(cityID) {
		return DailyCash{}, apperr.NotFound("City not found.")
	}
	var tz string
	err := s.deps.Pool.QueryRow(ctx, `SELECT timezone FROM cities WHERE id = $1`, cityID).Scan(&tz)
	if db.IsNoRows(err) {
		return DailyCash{}, apperr.NotFound("City not found.")
	}
	if err != nil {
		return DailyCash{}, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return DailyCash{}, err
	}
	now := s.deps.Clock.Now()
	day := now.In(loc)
	if date != "" {
		if day, err = time.ParseInLocation(time.DateOnly, date, loc); err != nil {
			return DailyCash{}, apperr.Validation(apperr.FieldError{Field: "date", Code: "INVALID_FORMAT", Detail: "YYYY-MM-DD"})
		}
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	to := from.AddDate(0, 0, 1)
	if from.After(now) {
		return DailyCash{}, apperr.Validation(apperr.FieldError{Field: "date", Code: "OUT_OF_RANGE", Detail: "must not be in the future"})
	}

	rep := DailyCash{CityID: cityID, Date: from.Format(time.DateOnly), Timezone: tz, GeneratedAt: now,
		Riders: []RiderCashDay{}, Restaurants: []RestaurantOweDay{}}
	var delivered int64
	err = s.deps.Pool.QueryRow(ctx, `SELECT
		  count(*) FILTER (WHERE placed_at >= $2 AND placed_at < $3)::int,
		  count(*) FILTER (WHERE status = 'DELIVERED' AND delivered_at >= $2 AND delivered_at < $3)::int,
		  count(*) FILTER (WHERE status IN ('CANCELLED','REJECTED','UNDELIVERABLE') AND closed_at >= $2 AND closed_at < $3)::int,
		  COALESCE(SUM(total_paise) FILTER (WHERE status = 'DELIVERED' AND delivered_at >= $2 AND delivered_at < $3), 0)::bigint
		FROM orders WHERE city_id = $1 AND (placed_at >= $2 OR delivered_at >= $2 OR closed_at >= $2)`,
		cityID, from, to).Scan(&rep.Orders.Placed, &rep.Orders.Delivered, &rep.Orders.Cancelled, &delivered)
	if err != nil {
		return DailyCash{}, err
	}
	rep.Orders.DeliveredValue = money.INR(money.Paise(delivered))

	if err := s.restaurantsOwed(ctx, &rep, cityID, from, to); err != nil {
		return DailyCash{}, err
	}
	if err := s.ridersCash(ctx, &rep, cityID, from, to); err != nil {
		return DailyCash{}, err
	}
	return rep, nil
}

func (s *service) restaurantsOwed(ctx context.Context, rep *DailyCash, cityID uuid.UUID, from, to time.Time) error {
	rows, err := s.deps.Pool.Query(ctx, `SELECT o.restaurant_id, r.name, o.status = 'DELIVERED',
		  o.item_total_paise + o.packaging_paise - o.discount_restaurant_paise, o.commission_bps,
		  COALESCE(o.restaurant_net_paise, 0)
		FROM orders o JOIN restaurants r ON r.id = o.restaurant_id
		WHERE o.city_id = $1 AND (
		      (o.status = 'DELIVERED' AND o.delivered_at >= $2 AND o.delivered_at < $3)
		   OR (o.status IN ('CANCELLED','UNDELIVERABLE') AND o.restaurant_net_paise > 0
		       AND o.closed_at >= $2 AND o.closed_at < $3))`, cityID, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[uuid.UUID]*RestaurantOweDay{}
	var owed, commission, compensation money.Paise
	for rows.Next() {
		var (
			id        uuid.UUID
			name      string
			delivered bool
			food, net int64
			bps       int
		)
		if err := rows.Scan(&id, &name, &delivered, &food, &bps, &net); err != nil {
			return err
		}
		r := byID[id]
		if r == nil {
			r = &RestaurantOweDay{RestaurantID: id, Name: name, FoodValue: money.INR(0), Commission: money.INR(0),
				Compensation: money.INR(0), Owed: money.INR(0)}
			byID[id] = r
		}
		if !delivered {
			r.Compensated++
			r.Compensation = money.INR(r.Compensation.Paise() + money.Paise(net))
			r.Owed = money.INR(r.Owed.Paise() + money.Paise(net))
			compensation += money.Paise(net)
			owed += money.Paise(net)
			continue
		}
		// Per order, as the restaurant app shows it (doc 13 §6.2), so the two always agree.
		c := money.Paise(food).MulBps(int64(bps))
		r.Delivered++
		r.FoodValue = money.INR(r.FoodValue.Paise() + money.Paise(food))
		r.Commission = money.INR(r.Commission.Paise() + c)
		r.Owed = money.INR(r.Owed.Paise() + money.Paise(food) - c)
		owed += money.Paise(food) - c
		commission += c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range byID {
		rep.Restaurants = append(rep.Restaurants, *r)
	}
	sort.Slice(rep.Restaurants, func(i, j int) bool { return rep.Restaurants[i].Name < rep.Restaurants[j].Name })
	rep.Totals.OwedToRestaurants = money.INR(owed)
	rep.Totals.Commission = money.INR(commission)
	rep.Totals.Compensation = money.INR(compensation)
	return nil
}

func (s *service) ridersCash(ctx context.Context, rep *DailyCash, cityID uuid.UUID, from, to time.Time) error {
	// Cash handed in is read from the audited cash adjustments that lowered a rider's balance.
	rows, err := s.deps.Pool.Query(ctx, `WITH del AS (
		  SELECT rider_id, count(*)::int AS n, COALESCE(SUM(cod_collected_paise), 0)::bigint AS cod
		    FROM deliveries WHERE city_id = $1 AND status = 'DELIVERED' AND delivered_at >= $2 AND delivered_at < $3
		   GROUP BY rider_id),
		handed AS (
		  SELECT resource_id AS rider_id,
		         COALESCE(SUM((changes->'cashInHandPaise'->>'from')::bigint - (changes->'cashInHandPaise'->>'to')::bigint), 0)::bigint AS amount
		    FROM audit_logs WHERE action = 'rider.cash_adjust' AND outcome = 'SUCCESS' AND city_id = $1
		     AND changes->>'direction' = 'DECREASE' AND occurred_at >= $2 AND occurred_at < $3
		   GROUP BY resource_id)
		SELECT r.id, COALESCE(u.full_name, ''), COALESCE(del.n, 0), COALESCE(del.cod, 0), COALESCE(handed.amount, 0),
		       COALESCE(a.cash_in_hand_paise, 0)
		  FROM riders r JOIN users u ON u.id = r.user_id
		  LEFT JOIN rider_availability a ON a.rider_id = r.id
		  LEFT JOIN del ON del.rider_id = r.id
		  LEFT JOIN handed ON handed.rider_id = r.id
		 WHERE r.city_id = $1 AND (del.rider_id IS NOT NULL OR handed.rider_id IS NOT NULL)
		 ORDER BY u.full_name NULLS LAST, r.id`, cityID, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	var cod, handed money.Paise
	for rows.Next() {
		var (
			r               RiderCashDay
			c, h, inHandNow int64
		)
		if err := rows.Scan(&r.RiderID, &r.Name, &r.Deliveries, &c, &h, &inHandNow); err != nil {
			return err
		}
		r.CodCollected, r.HandedIn, r.CashInHand = money.INR(money.Paise(c)), money.INR(money.Paise(h)), money.INR(money.Paise(inHandNow))
		cod += money.Paise(c)
		handed += money.Paise(h)
		rep.Riders = append(rep.Riders, r)
	}
	rep.Totals.CodCollected = money.INR(cod)
	rep.Totals.HandedIn = money.INR(handed)
	return rows.Err()
}

func (s *service) handleDailyCash(w http.ResponseWriter, r *http.Request) {
	if httpx.AudienceFrom(r.Context()) != auth.AudienceAdmin {
		httpx.Error(w, r, apperr.NotFound("Not found."))
		return
	}
	httpx.Require(reportRoles...)(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		cityID, err := uuid.Parse(r.URL.Query().Get("cityId"))
		if err != nil {
			httpx.Error(w, r, apperr.Validation(apperr.FieldError{Field: "cityId", Code: "REQUIRED", Detail: "a city id"}))
			return
		}
		rep, err := s.DailyCash(r.Context(), httpx.Principal(r), cityID, r.URL.Query().Get("date"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, rep)
	})(w, r)
}
