package catalog

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// Partner menu editing (doc 05 §3, doc 11 §2.4). Owners and staff with MENU_EDIT change the menu;
// any member may switch an item in or out of stock. Every structural change bumps
// restaurants.menu_version so carts priced against an older menu are re-checked.

const (
	maxAddonsPerGroup     = 30
	maxAvailabilityPeriod = 7 * 24 * time.Hour
	maxItemPricePaise     = 10000000
	maxPackagingPaise     = 10000
	maxAddonPricePaise    = 1000000
)

// CategoryInput is createMenuCategory's body.
type CategoryInput struct {
	Name      string            `json:"name"`
	NameI18n  map[string]string `json:"nameI18n"`
	SortOrder *int              `json:"sortOrder"`
}

// CategoryPatch is updateMenuCategory's body; nil fields stay as they are. A nameI18n replaces
// the stored translations as a whole.
type CategoryPatch struct {
	Name      *string           `json:"name"`
	NameI18n  map[string]string `json:"nameI18n"`
	SortOrder *int              `json:"sortOrder"`
	IsActive  *bool             `json:"isActive"`
}

// ItemInput is createMenuItem's body; ItemPatch reuses it with every field optional. The
// translation maps replace the stored ones as a whole; imageFileId null removes the photo.
type ItemInput struct {
	CategoryID      *uuid.UUID        `json:"categoryId"`
	Name            *string           `json:"name"`
	NameI18n        map[string]string `json:"nameI18n"`
	Description     *string           `json:"description"`
	DescriptionI18n map[string]string `json:"descriptionI18n"`
	VegType         *string           `json:"vegType"`
	Price           *money.Money      `json:"price"`
	Packaging       *money.Money      `json:"packaging"`
	ImageFileID     optionalID        `json:"imageFileId"`
	IsRecommended   *bool             `json:"isRecommended"`
	SpiceLevel      *int              `json:"spiceLevel"`
	Serves          *int              `json:"serves"`
	AddonGroupIDs   []uuid.UUID       `json:"addonGroupIds"`
}

// AvailabilityInput is setMenuItemAvailability's body.
type AvailabilityInput struct {
	IsAvailable bool    `json:"isAvailable"`
	Until       *string `json:"until"`
}

// AddonInput is one add-on in an add-on group.
type AddonInput struct {
	Name     string            `json:"name"`
	NameI18n map[string]string `json:"nameI18n"`
	Price    money.Money       `json:"price"`
	VegType  string            `json:"vegType"`
}

// AddonGroupInput is createAddonGroup's body.
type AddonGroupInput struct {
	Name      string            `json:"name"`
	NameI18n  map[string]string `json:"nameI18n"`
	MinSelect int               `json:"minSelect"`
	MaxSelect int               `json:"maxSelect"`
	Addons    []AddonInput      `json:"addons"`
}

func validVeg(v string) bool { return v == "VEG" || v == "NON_VEG" || v == "EGG" }

func checkMoney(field string, m *money.Money, maxPaise int64) error {
	if m.Currency != "" && m.Currency != money.CurrencyINR {
		return fieldErr(field+".currency", "INVALID_CURRENCY", "prices are in INR")
	}
	if m.AmountPaise < 0 || m.AmountPaise > maxPaise {
		return fieldErr(field+".amountPaise", "OUT_OF_RANGE", "price is out of range")
	}
	return nil
}

// menuEditor loads an approved member who may change the menu, locking the restaurant row so
// menu writes for one outlet are serialised.
func (s *service) menuEditor(ctx context.Context, tx pgx.Tx, userID, restaurantID uuid.UUID) (membership, string, error) {
	m, err := s.operator(ctx, tx, userID, restaurantID, true)
	if err != nil {
		return m, "", err
	}
	if !m.canEditMenu() {
		return m, "", apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to edit the menu.")
	}
	var diet string
	if err := tx.QueryRow(ctx, `SELECT diet_type FROM restaurants WHERE id = $1`, restaurantID).Scan(&diet); err != nil {
		return m, "", err
	}
	return m, diet, nil
}

func bumpMenu(ctx context.Context, tx pgx.Tx, restaurantID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE restaurants SET menu_version = menu_version + 1 WHERE id = $1`, restaurantID)
	return err
}

// PartnerMenu returns the full editable menu: every category, every item, with item versions.
func (s *service) PartnerMenu(ctx context.Context, userID, restaurantID uuid.UUID) (Menu, error) {
	if _, err := s.operator(ctx, s.deps.Pool, userID, restaurantID, false); err != nil {
		return Menu{}, err
	}
	return s.loadMenu(ctx, restaurantID, true)
}

// CreateCategory adds a menu category.
func (s *service) CreateCategory(ctx context.Context, userID, restaurantID uuid.UUID, in CategoryInput) (MenuCategory, error) {
	in.Name = strings.TrimSpace(in.Name)
	if n := len([]rune(in.Name)); n < 1 || n > 60 {
		return MenuCategory{}, fieldErr("name", "OUT_OF_RANGE", "use 1 to 60 characters")
	}
	if restrictedTerm(in.Name) != "" {
		return MenuCategory{}, fieldErr("name", "RESTRICTED_TERM", "alcohol and tobacco cannot be listed")
	}
	i18n, err := cleanI18n("nameI18n", in.NameI18n, 60)
	if err != nil {
		return MenuCategory{}, err
	}
	active := true
	c := MenuCategory{ID: s.deps.IDs.NewID(), Name: in.Name, NameI18n: i18nMap(i18n), Items: []MenuItem{}, IsActive: &active, Version: 1}
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, _, err := s.menuEditor(ctx, tx, userID, restaurantID); err != nil {
			return err
		}
		sort := 0
		if in.SortOrder != nil {
			sort = *in.SortOrder
		} else if err := tx.QueryRow(ctx, `SELECT coalesce(max(sort_order), 0) + 10 FROM menu_categories WHERE restaurant_id = $1`,
			restaurantID).Scan(&sort); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO menu_categories (id, restaurant_id, name, name_i18n, sort_order)
			VALUES ($1, $2, $3, $4, $5)`, c.ID, restaurantID, c.Name, i18n, sort)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "A category with this name already exists.")
		}
		if err != nil {
			return err
		}
		return bumpMenu(ctx, tx, restaurantID)
	})
	return c, err
}

// UpdateCategory renames, translates, reorders or hides a category (If-Match on its version).
// A hidden category and its items leave the public menu.
func (s *service) UpdateCategory(ctx context.Context, userID, restaurantID, categoryID uuid.UUID, ifMatch int, p CategoryPatch) (MenuCategory, error) {
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, _, err := s.menuEditor(ctx, tx, userID, restaurantID); err != nil {
			return err
		}
		var (
			name    string
			i18n    []byte
			sort    int
			active  bool
			version int
		)
		err := tx.QueryRow(ctx, `SELECT name, name_i18n, sort_order, is_active, version FROM menu_categories
			WHERE id = $1 AND restaurant_id = $2 AND archived_at IS NULL FOR UPDATE`, categoryID, restaurantID).
			Scan(&name, &i18n, &sort, &active, &version)
		if db.IsNoRows(err) {
			return apperr.NotFound("Menu category not found.")
		}
		if err != nil {
			return err
		}
		if ifMatch != version {
			return apperr.PreconditionFailed(version)
		}
		if p.Name != nil {
			name = strings.TrimSpace(*p.Name)
			if n := len([]rune(name)); n < 1 || n > 60 {
				return fieldErr("name", "OUT_OF_RANGE", "use 1 to 60 characters")
			}
			if restrictedTerm(name) != "" {
				return fieldErr("name", "RESTRICTED_TERM", "alcohol and tobacco cannot be listed")
			}
		}
		if p.NameI18n != nil {
			if i18n, err = cleanI18n("nameI18n", p.NameI18n, 60); err != nil {
				return err
			}
		}
		if p.SortOrder != nil {
			sort = *p.SortOrder
		}
		if p.IsActive != nil {
			active = *p.IsActive
		}
		_, err = tx.Exec(ctx, `UPDATE menu_categories SET name = $3, name_i18n = $4, sort_order = $5, is_active = $6,
			version = version + 1 WHERE id = $1 AND restaurant_id = $2`, categoryID, restaurantID, name, i18n, sort, active)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "A category with this name already exists.")
		}
		if err != nil {
			return err
		}
		return bumpMenu(ctx, tx, restaurantID)
	})
	if err != nil {
		return MenuCategory{}, err
	}
	m, err := s.loadMenu(ctx, restaurantID, true)
	if err != nil {
		return MenuCategory{}, err
	}
	for _, c := range m.Categories {
		if c.ID == categoryID {
			return c, nil
		}
	}
	return MenuCategory{}, apperr.NotFound("Menu category not found.")
}

// itemState is an item's stored fields, patched and then validated as a whole.
type itemState struct {
	categoryID              uuid.UUID
	name                    string
	i18n, descI18n          []byte
	description             *string
	image                   *uuid.UUID
	vegType                 string
	pricePaise, packagePais int64
	recommended             bool
	spice, serves           *int
}

func applyItem(st *itemState, in ItemInput, create bool) error {
	if create {
		switch {
		case in.CategoryID == nil:
			return fieldErr("categoryId", "REQUIRED", "pick a category")
		case in.Name == nil:
			return fieldErr("name", "REQUIRED", "name the item")
		case in.VegType == nil:
			return fieldErr("vegType", "REQUIRED", "mark the item veg, non-veg or egg")
		case in.Price == nil:
			return fieldErr("price", "REQUIRED", "set a price")
		}
	}
	if in.ImageFileID.Set {
		st.image = in.ImageFileID.ID
	}
	if in.CategoryID != nil {
		st.categoryID = *in.CategoryID
	}
	if in.Name != nil {
		st.name = strings.TrimSpace(*in.Name)
	}
	if in.NameI18n != nil {
		b, err := cleanI18n("nameI18n", in.NameI18n, 80)
		if err != nil {
			return err
		}
		st.i18n = b
	}
	if in.Description != nil {
		st.description = trimPtr(in.Description)
	}
	if in.DescriptionI18n != nil {
		b, err := cleanI18n("descriptionI18n", in.DescriptionI18n, 300)
		if err != nil {
			return err
		}
		st.descI18n = b
	}
	if in.VegType != nil {
		st.vegType = *in.VegType
	}
	if in.Price != nil {
		if err := checkMoney("price", in.Price, maxItemPricePaise); err != nil {
			return err
		}
		st.pricePaise = in.Price.AmountPaise
	}
	if in.Packaging != nil {
		if err := checkMoney("packaging", in.Packaging, maxPackagingPaise); err != nil {
			return err
		}
		st.packagePais = in.Packaging.AmountPaise
	}
	if in.IsRecommended != nil {
		st.recommended = *in.IsRecommended
	}
	if in.SpiceLevel != nil {
		st.spice = in.SpiceLevel
	}
	if in.Serves != nil {
		st.serves = in.Serves
	}

	switch n := len([]rune(st.name)); {
	case n < 1 || n > 80:
		return fieldErr("name", "OUT_OF_RANGE", "use 1 to 80 characters")
	case restrictedTerm(st.name) != "":
		return fieldErr("name", "RESTRICTED_TERM", "alcohol and tobacco cannot be listed")
	}
	if st.description != nil {
		if len([]rune(*st.description)) > 300 {
			return fieldErr("description", "TOO_LONG", "use at most 300 characters")
		}
		if restrictedTerm(*st.description) != "" {
			return fieldErr("description", "RESTRICTED_TERM", "alcohol and tobacco cannot be listed")
		}
	}
	if !validVeg(st.vegType) {
		return fieldErr("vegType", "INVALID_ENUM", "must be VEG, NON_VEG or EGG")
	}
	if st.spice != nil && (*st.spice < 0 || *st.spice > 3) {
		return fieldErr("spiceLevel", "OUT_OF_RANGE", "must be 0 to 3")
	}
	if st.serves != nil && (*st.serves < 1 || *st.serves > 20) {
		return fieldErr("serves", "OUT_OF_RANGE", "must be 1 to 20")
	}
	return nil
}

// checkItemLinks enforces dietary integrity (doc 05 §3.3): a pure-veg outlet lists only veg
// items, and a veg item cannot offer non-veg or egg add-ons. It also checks the category and
// add-on groups belong to the outlet.
func checkItemLinks(ctx context.Context, tx pgx.Tx, restaurantID uuid.UUID, diet string, st itemState, groups []uuid.UUID) error {
	if diet == "PURE_VEG" && st.vegType != "VEG" {
		return fieldErr("vegType", "DIET_MISMATCH", "a pure-veg outlet can only list veg items")
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_categories WHERE id = $1 AND restaurant_id = $2 AND archived_at IS NULL)`,
		st.categoryID, restaurantID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fieldErr("categoryId", "UNKNOWN_CATEGORY", "pick a category from this menu")
	}
	if len(groups) == 0 {
		return nil
	}
	var found, nonVeg int
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT g.id),
		       count(a.id) FILTER (WHERE a.veg_type <> 'VEG' AND a.archived_at IS NULL)
		  FROM addon_groups g LEFT JOIN addons a ON a.addon_group_id = g.id
		 WHERE g.id = ANY($1) AND g.restaurant_id = $2 AND g.archived_at IS NULL`, groups, restaurantID).Scan(&found, &nonVeg); err != nil {
		return err
	}
	if found != len(uniqueIDs(groups)) {
		return fieldErr("addonGroupIds", "UNKNOWN_ADDON_GROUP", "pick add-on groups from this menu")
	}
	if st.vegType == "VEG" && nonVeg > 0 {
		return fieldErr("addonGroupIds", "DIET_MISMATCH", "a veg item cannot offer non-veg or egg add-ons")
	}
	return nil
}

func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func linkGroups(ctx context.Context, tx pgx.Tx, restaurantID, itemID uuid.UUID, groups []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `DELETE FROM menu_item_addon_groups WHERE menu_item_id = $1`, itemID); err != nil {
		return err
	}
	for i, g := range uniqueIDs(groups) {
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_addon_groups (menu_item_id, addon_group_id, restaurant_id, sort_order)
			VALUES ($1, $2, $3, $4)`, itemID, g, restaurantID, i); err != nil {
			return err
		}
	}
	return nil
}

// partnerItem returns one item from the editable menu.
func (s *service) partnerItem(ctx context.Context, restaurantID, itemID uuid.UUID) (MenuItem, error) {
	m, err := s.loadMenu(ctx, restaurantID, true)
	if err != nil {
		return MenuItem{}, err
	}
	for _, c := range m.Categories {
		for _, it := range c.Items {
			if it.ID == itemID {
				return it, nil
			}
		}
	}
	return MenuItem{}, apperr.NotFound("Menu item not found.")
}

// CreateItem adds a menu item.
func (s *service) CreateItem(ctx context.Context, userID, restaurantID uuid.UUID, in ItemInput) (MenuItem, error) {
	st := itemState{i18n: []byte("{}"), descI18n: []byte("{}")}
	if err := applyItem(&st, in, true); err != nil {
		return MenuItem{}, err
	}
	id := s.deps.IDs.NewID()
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		_, diet, err := s.menuEditor(ctx, tx, userID, restaurantID)
		if err != nil {
			return err
		}
		if err := checkItemLinks(ctx, tx, restaurantID, diet, st, in.AddonGroupIDs); err != nil {
			return err
		}
		if st.image != nil {
			if err := checkImage(ctx, tx, files.New(s.deps), userID, *st.image, files.PurposeMenuImage, "imageFileId"); err != nil {
				return err
			}
		}
		var sort int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(sort_order), 0) + 10 FROM menu_items WHERE category_id = $1`,
			st.categoryID).Scan(&sort); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO menu_items (id, restaurant_id, category_id, name, name_i18n, description,
			  description_i18n, veg_type, price_paise, packaging_paise, image_file_id, is_recommended, spice_level, serves, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
			id, restaurantID, st.categoryID, st.name, st.i18n, st.description, st.descI18n, st.vegType, st.pricePaise,
			st.packagePais, st.image, st.recommended, st.spice, st.serves, sort); err != nil {
			return err
		}
		if err := linkGroups(ctx, tx, restaurantID, id, in.AddonGroupIDs); err != nil {
			return err
		}
		return bumpMenu(ctx, tx, restaurantID)
	})
	if err != nil {
		return MenuItem{}, err
	}
	return s.partnerItem(ctx, restaurantID, id)
}

// lockItem loads an item of the outlet for update; archived items are gone.
func lockItem(ctx context.Context, tx pgx.Tx, restaurantID, itemID uuid.UUID) (itemState, int, error) {
	var (
		st      itemState
		version int
	)
	err := tx.QueryRow(ctx, `SELECT category_id, name, name_i18n, description, description_i18n, veg_type, price_paise,
		       packaging_paise, image_file_id, is_recommended, spice_level, serves, version
		  FROM menu_items WHERE id = $1 AND restaurant_id = $2 AND archived_at IS NULL FOR UPDATE`, itemID, restaurantID).
		Scan(&st.categoryID, &st.name, &st.i18n, &st.description, &st.descI18n, &st.vegType, &st.pricePaise,
			&st.packagePais, &st.image, &st.recommended, &st.spice, &st.serves, &version)
	if db.IsNoRows(err) {
		return st, 0, apperr.NotFound("Menu item not found.")
	}
	return st, version, err
}

// UpdateItem changes a menu item (If-Match on the item version).
func (s *service) UpdateItem(ctx context.Context, userID, restaurantID, itemID uuid.UUID, ifMatch int, in ItemInput) (MenuItem, error) {
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		_, diet, err := s.menuEditor(ctx, tx, userID, restaurantID)
		if err != nil {
			return err
		}
		st, version, err := lockItem(ctx, tx, restaurantID, itemID)
		if err != nil {
			return err
		}
		if ifMatch != version {
			return apperr.PreconditionFailed(version)
		}
		before := st.image
		if err := applyItem(&st, in, false); err != nil {
			return err
		}
		if st.image != nil && (before == nil || *before != *st.image) {
			if err := checkImage(ctx, tx, files.New(s.deps), userID, *st.image, files.PurposeMenuImage, "imageFileId"); err != nil {
				return err
			}
		}
		groups := in.AddonGroupIDs
		if groups == nil {
			// Re-check the existing links against a changed veg type.
			rows, err := tx.Query(ctx, `SELECT addon_group_id FROM menu_item_addon_groups WHERE menu_item_id = $1`, itemID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var g uuid.UUID
				if err := rows.Scan(&g); err != nil {
					rows.Close()
					return err
				}
				groups = append(groups, g)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		if err := checkItemLinks(ctx, tx, restaurantID, diet, st, groups); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE menu_items SET category_id = $3, name = $4, name_i18n = $5, description = $6,
			description_i18n = $7, veg_type = $8, price_paise = $9, packaging_paise = $10, image_file_id = $11,
			is_recommended = $12, spice_level = $13, serves = $14, version = version + 1 WHERE id = $1 AND restaurant_id = $2`,
			itemID, restaurantID, st.categoryID, st.name, st.i18n, st.description, st.descI18n, st.vegType, st.pricePaise,
			st.packagePais, st.image, st.recommended, st.spice, st.serves); err != nil {
			return err
		}
		if in.AddonGroupIDs != nil {
			if err := linkGroups(ctx, tx, restaurantID, itemID, in.AddonGroupIDs); err != nil {
				return err
			}
		}
		return bumpMenu(ctx, tx, restaurantID)
	})
	if err != nil {
		return MenuItem{}, err
	}
	return s.partnerItem(ctx, restaurantID, itemID)
}

// ArchiveItem removes an item from the menu. Past orders keep their own copy of it.
func (s *service) ArchiveItem(ctx context.Context, userID, restaurantID, itemID uuid.UUID) error {
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, _, err := s.menuEditor(ctx, tx, userID, restaurantID); err != nil {
			return err
		}
		if _, _, err := lockItem(ctx, tx, restaurantID, itemID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE menu_items SET archived_at = $2, version = version + 1 WHERE id = $1`,
			itemID, s.deps.Clock.Now()); err != nil {
			return err
		}
		return bumpMenu(ctx, tx, restaurantID)
	})
}

// SetAvailability switches an item in or out of stock, optionally until a time within 7 days.
// Any member may do this; last write wins and the menu version does not change.
func (s *service) SetAvailability(ctx context.Context, userID, restaurantID, itemID uuid.UUID, in AvailabilityInput) error {
	now := s.deps.Clock.Now()
	var until *time.Time
	if in.Until != nil && *in.Until != "" {
		if in.IsAvailable {
			return fieldErr("until", "NOT_ALLOWED", "only an out-of-stock switch takes an end time")
		}
		t, err := time.Parse(time.RFC3339, *in.Until)
		if err != nil {
			return fieldErr("until", "INVALID_TIME", "use an RFC 3339 time")
		}
		if !t.After(now) || t.Sub(now) > maxAvailabilityPeriod {
			return fieldErr("until", "OUT_OF_RANGE", "must be in the next 7 days")
		}
		until = &t
	}
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := s.operator(ctx, tx, userID, restaurantID, false); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE menu_items SET is_available = $3, unavailable_until = $4
			WHERE id = $1 AND restaurant_id = $2 AND archived_at IS NULL`, itemID, restaurantID, in.IsAvailable, until)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Menu item not found.")
		}
		return nil
	})
}

// CreateAddonGroup adds an add-on group with its add-ons.
func (s *service) CreateAddonGroup(ctx context.Context, userID, restaurantID uuid.UUID, in AddonGroupInput) (AddonGroup, error) {
	in.Name = strings.TrimSpace(in.Name)
	if n := len([]rune(in.Name)); n < 1 || n > 60 {
		return AddonGroup{}, fieldErr("name", "OUT_OF_RANGE", "use 1 to 60 characters")
	}
	if len(in.Addons) == 0 || len(in.Addons) > maxAddonsPerGroup {
		return AddonGroup{}, fieldErr("addons", "OUT_OF_RANGE", "add 1 to 30 add-ons")
	}
	if in.MinSelect < 0 || in.MaxSelect < 1 || in.MinSelect > in.MaxSelect || in.MaxSelect > 20 {
		return AddonGroup{}, fieldErr("maxSelect", "OUT_OF_RANGE", "need 0 ≤ minSelect ≤ maxSelect ≤ 20")
	}
	if in.MaxSelect > len(in.Addons) {
		return AddonGroup{}, fieldErr("maxSelect", "OUT_OF_RANGE", "cannot pick more add-ons than the group has")
	}
	groupI18n, err := cleanI18n("nameI18n", in.NameI18n, 60)
	if err != nil {
		return AddonGroup{}, err
	}
	g := AddonGroup{ID: s.deps.IDs.NewID(), Name: in.Name, NameI18n: i18nMap(groupI18n), MinSelect: in.MinSelect,
		MaxSelect: in.MaxSelect, Addons: []Addon{}}
	addonI18n := make([][]byte, len(in.Addons))
	for i := range in.Addons {
		a := &in.Addons[i]
		a.Name = strings.TrimSpace(a.Name)
		f := "addons[" + itoa(i) + "]"
		if n := len([]rune(a.Name)); n < 1 || n > 60 {
			return AddonGroup{}, fieldErr(f+".name", "OUT_OF_RANGE", "use 1 to 60 characters")
		}
		if restrictedTerm(a.Name) != "" {
			return AddonGroup{}, fieldErr(f+".name", "RESTRICTED_TERM", "alcohol and tobacco cannot be listed")
		}
		if !validVeg(a.VegType) {
			return AddonGroup{}, fieldErr(f+".vegType", "INVALID_ENUM", "must be VEG, NON_VEG or EGG")
		}
		if err := checkMoney(f+".price", &a.Price, maxAddonPricePaise); err != nil {
			return AddonGroup{}, err
		}
		if addonI18n[i], err = cleanI18n(f+".nameI18n", a.NameI18n, 60); err != nil {
			return AddonGroup{}, err
		}
		g.Addons = append(g.Addons, Addon{ID: s.deps.IDs.NewID(), Name: a.Name, NameI18n: i18nMap(addonI18n[i]),
			Price: money.INR(money.Paise(a.Price.AmountPaise)), VegType: a.VegType, IsAvailable: true})
	}
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		_, diet, err := s.menuEditor(ctx, tx, userID, restaurantID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO addon_groups (id, restaurant_id, name, name_i18n, min_select, max_select)
			VALUES ($1, $2, $3, $4, $5, $6)`, g.ID, restaurantID, g.Name, groupI18n, g.MinSelect, g.MaxSelect); err != nil {
			return err
		}
		for i, a := range g.Addons {
			if diet == "PURE_VEG" && a.VegType != "VEG" {
				return fieldErr("addons["+itoa(i)+"].vegType", "DIET_MISMATCH", "a pure-veg outlet can only list veg add-ons")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO addons (id, addon_group_id, name, name_i18n, price_paise, veg_type, sort_order)
				VALUES ($1, $2, $3, $4, $5, $6, $7)`, a.ID, g.ID, a.Name, addonI18n[i], a.Price.AmountPaise, a.VegType, i); err != nil {
				return err
			}
		}
		return bumpMenu(ctx, tx, restaurantID)
	})
	return g, err
}

var localeRe = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

func itoa(i int) string { return strconv.Itoa(i) }
