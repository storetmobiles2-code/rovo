package catalog

import (
	"context"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

func (s *service) PricingMenu(ctx context.Context, restaurantID uuid.UUID, itemIDs []uuid.UUID) (PricingMenu, error) {
	now := s.deps.Clock.Now()
	rows, err := s.loadRestaurants(ctx, restaurantFilter{ids: []uuid.UUID{restaurantID}}, now)
	if err != nil {
		return PricingMenu{}, err
	}
	if len(rows) == 0 {
		return PricingMenu{}, apperr.NotFound("Restaurant not found.")
	}
	r := &rows[0]
	g, err := s.geo()
	if err != nil {
		return PricingMenu{}, err
	}
	paused, err := g.PausedZones(ctx, r.cityID)
	if err != nil {
		return PricingMenu{}, err
	}
	card, _ := s.card(r, nil, paused, now)
	pm := PricingMenu{
		RestaurantID: r.id, CityID: r.cityID, ZoneID: r.zoneID, Location: r.location, MaxRadiusM: r.maxRadiusM,
		PrepMin: r.prepMin, MenuVersion: r.menuVersion, Timezone: r.tz, Availability: card.Availability,
		ZonePaused: paused[r.zoneID], OpensAt: card.OpensAt, Items: map[uuid.UUID]PricingItem{},
	}
	err = s.deps.Pool.QueryRow(ctx, `SELECT packaging_mode, packaging_per_order_paise, min_order_paise
		FROM restaurants WHERE id = $1`, restaurantID).Scan(&pm.PackagingMode, &pm.PackagingPerOrderPaise, &pm.MinOrderPaise)
	if db.IsNoRows(err) {
		return PricingMenu{}, apperr.NotFound("Restaurant not found.")
	}
	if err != nil {
		return PricingMenu{}, err
	}
	if len(itemIDs) == 0 {
		return pm, nil
	}

	// The public menu is what a customer can order: live items in visible categories.
	menu, err := s.loadMenu(ctx, restaurantID, false)
	if err != nil {
		return PricingMenu{}, err
	}
	listed := map[uuid.UUID]MenuItem{}
	for _, c := range menu.Categories {
		for _, it := range c.Items {
			listed[it.ID] = it
		}
	}

	// Every requested item of this restaurant, archived or hidden ones included, so a cart line
	// for a withdrawn dish can still be named when it is flagged.
	irows, err := s.deps.Pool.Query(ctx, `SELECT id, name, name_i18n, veg_type, price_paise, packaging_paise, tax_category
		FROM menu_items WHERE restaurant_id = $1 AND id = ANY($2)`, restaurantID, itemIDs)
	if err != nil {
		return PricingMenu{}, err
	}
	for irows.Next() {
		var (
			it               PricingItem
			i18n             []byte
			price, packaging int64
		)
		if err := irows.Scan(&it.ID, &it.Name, &i18n, &it.VegType, &price, &packaging, &it.TaxCategory); err != nil {
			irows.Close()
			return PricingMenu{}, err
		}
		if m, ok := listed[it.ID]; ok {
			it.MenuItem, it.Listed = m, true
		} else {
			it.NameI18n = i18nMap(i18n)
			it.Price, it.Packaging = money.INR(money.Paise(price)), money.INR(money.Paise(packaging))
			it.Variants, it.AddonGroups = []ItemVariant{}, []AddonGroup{}
		}
		it.VariantPackagingPaise = map[uuid.UUID]int64{}
		pm.Items[it.ID] = it
	}
	irows.Close()
	if err := irows.Err(); err != nil {
		return PricingMenu{}, err
	}

	vrows, err := s.deps.Pool.Query(ctx, `SELECT v.menu_item_id, v.id, v.packaging_paise FROM item_variants v
		WHERE v.menu_item_id = ANY($1) AND v.archived_at IS NULL AND v.packaging_paise IS NOT NULL`, itemIDs)
	if err != nil {
		return PricingMenu{}, err
	}
	defer vrows.Close()
	for vrows.Next() {
		var (
			itemID, variantID uuid.UUID
			packaging         int64
		)
		if err := vrows.Scan(&itemID, &variantID, &packaging); err != nil {
			return PricingMenu{}, err
		}
		if it, ok := pm.Items[itemID]; ok {
			it.VariantPackagingPaise[variantID] = packaging
		}
	}
	return pm, vrows.Err()
}
