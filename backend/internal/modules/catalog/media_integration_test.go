//go:build integration

package catalog_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
)

// mediaUpload uploads and completes a PNG of the given purpose and returns its file id.
func (e *partnerEnv) mediaUpload(c *apptest.Client, purpose string) string {
	e.t.Helper()
	img := pngImage(e.t)
	init := c.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": purpose, "contentType": "image/png", "sizeBytes": len(img)})
	want(e.t, init, http.StatusOK)
	id := init.JSON["fileId"].(string)
	e.put(id, img)
	want(e.t, c.Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil), http.StatusOK, `"status":"READY"`)
	return id
}

// menuItem returns the menu item with the given id from a menu response.
func menuItem(t *testing.T, menu *apptest.Response, id string) map[string]any {
	t.Helper()
	for _, c := range menu.JSON["categories"].([]any) {
		for _, it := range c.(map[string]any)["items"].([]any) {
			if m := it.(map[string]any); m["id"] == id {
				return m
			}
		}
	}
	t.Fatalf("item %s not in menu %s", id, menu.Body)
	return nil
}

func TestMenuImagesAndTeluguNames(t *testing.T) {
	e := newPartnerEnv(t)
	rid := e.scalar(`SELECT id::text FROM restaurants WHERE name = 'Demo Biryani House'`)
	outlet := "/api/v1/partner/restaurants/" + rid
	owner := e.partner(biryaniOwner)
	public := e.Client(apptest.CustomerHost)
	menuPath := "/api/v1/public/restaurants/" + rid + "/menu"
	before := public.Do(http.MethodGet, menuPath, nil)
	want(t, before, http.StatusOK)
	oldTag := before.Header().Get("ETag")

	// A category and an item with Telugu names, a Telugu description and a photo.
	cat := owner.Do(http.MethodPost, outlet+"/menu-categories", map[string]any{"name": "Kebabs", "nameI18n": map[string]string{"te": "కబాబులు"}})
	want(t, cat, http.StatusCreated, `"te":"కబాబులు"`, `"isActive":true`, `"version":1`)
	catID := cat.JSON["id"].(string)
	photo := e.mediaUpload(owner, "MENU_IMAGE")
	item := owner.Do(http.MethodPost, outlet+"/menu-items", map[string]any{
		"categoryId": catID, "name": "Chicken Tikka", "nameI18n": map[string]string{"te": "చికెన్ టిక్కా"},
		"description": "Charcoal grilled", "descriptionI18n": map[string]string{"te": "బొగ్గుపై కాల్చినది"},
		"vegType": "NON_VEG", "price": inr(24000), "imageFileId": photo,
	})
	want(t, item, http.StatusCreated, `"id":"`+photo+`"`, "/media/menu_image/", `"width":200`, `"height":150`,
		"చికెన్ టిక్కా", "బొగ్గుపై కాల్చినది")
	itemID := item.JSON["id"].(string)
	itemPath := outlet + "/menu-items/" + itemID

	// Customers see the photo and the Telugu text, and the menu ETag moved on.
	after := public.Do(http.MethodGet, menuPath, nil)
	want(t, after, http.StatusOK, "కబాబులు")
	img, _ := menuItem(t, after, itemID)["image"].(map[string]any)
	if img == nil || img["id"] != photo || img["url"] == "" || img["variants"] == nil {
		t.Fatalf("public item image = %v", img)
	}
	if menuItem(t, after, itemID)["descriptionI18n"].(map[string]any)["te"] != "బొగ్గుపై కాల్చినది" {
		t.Fatalf("public item lacks its Telugu description: %s", after.Body)
	}
	newTag := after.Header().Get("ETag")
	if newTag == "" || newTag == oldTag {
		t.Fatalf("menu ETag %q did not change from %q", newTag, oldTag)
	}
	want(t, public.DoWith(http.MethodGet, menuPath, nil, http.Header{"If-None-Match": {oldTag}}), http.StatusOK)
	want(t, public.DoWith(http.MethodGet, menuPath, nil, http.Header{"If-None-Match": {newTag}}), http.StatusNotModified)

	// Search finds the dish by its Telugu name, with its photo.
	want(t, public.Do(http.MethodGet, "/api/v1/public/search?q="+url.QueryEscape("టిక్కా")+"&lat=16.7488&lng=78.0035", nil),
		http.StatusOK, `"id":"`+photo+`"`)

	// Only a completed menu image of the caller's own can be used.
	logo := e.mediaUpload(owner, "RESTAURANT_LOGO")
	want(t, owner.DoWith(http.MethodPatch, itemPath, map[string]any{"imageFileId": logo}, etag(t, item)), http.StatusBadRequest, "WRONG_PURPOSE")
	pending := owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE", "contentType": "image/png", "sizeBytes": 100})
	want(t, owner.DoWith(http.MethodPatch, itemPath, map[string]any{"imageFileId": pending.JSON["fileId"]}, etag(t, item)),
		http.StatusBadRequest, "NOT_READY")
	someoneElses := e.mediaUpload(e.partner(outsiderPhone), "MENU_IMAGE")
	want(t, owner.DoWith(http.MethodPatch, itemPath, map[string]any{"imageFileId": someoneElses}, etag(t, item)), http.StatusBadRequest, "NOT_FOUND")
	want(t, owner.Do(http.MethodPost, outlet+"/menu-items", map[string]any{"categoryId": catID, "name": "Seekh Kebab",
		"vegType": "NON_VEG", "price": inr(20000), "imageFileId": someoneElses}), http.StatusBadRequest, "imageFileId")

	// Editing other fields keeps the photo; null removes it; a new photo replaces it.
	renamed := owner.DoWith(http.MethodPatch, itemPath, map[string]any{"nameI18n": map[string]string{"te": "చికెన్ టిక్కా కబాబ్"}}, etag(t, item))
	want(t, renamed, http.StatusOK, "చికెన్ టిక్కా కబాబ్", `"id":"`+photo+`"`)
	cleared := owner.DoWith(http.MethodPatch, itemPath, map[string]any{"imageFileId": nil}, etag(t, renamed))
	want(t, cleared, http.StatusOK, `"image":null`, "చికెన్ టిక్కా కబాబ్")
	if e.scalar(`SELECT coalesce(image_file_id::text, 'none') FROM menu_items WHERE id = $1`, itemID) != "none" {
		t.Fatal("cleared image is still stored")
	}
	second := e.mediaUpload(owner, "MENU_IMAGE")
	want(t, owner.DoWith(http.MethodPatch, itemPath, map[string]any{"imageFileId": second}, etag(t, cleared)), http.StatusOK, `"id":"`+second+`"`)
	if tag := public.Do(http.MethodGet, menuPath, nil).Header().Get("ETag"); tag == newTag {
		t.Fatal("changing the photo did not change the menu ETag")
	}

	// Translations are checked like the names they translate.
	want(t, owner.Do(http.MethodPost, outlet+"/menu-categories", map[string]any{"name": "Rolls", "nameI18n": map[string]string{"telugu": "రోల్స్"}}),
		http.StatusBadRequest, "INVALID_LOCALE")
	want(t, owner.DoWith(http.MethodPatch, itemPath, map[string]any{"descriptionI18n": map[string]string{"te": "chilled beer"}}, etag(t, cleared)),
		http.StatusPreconditionFailed)
	latest := owner.Do(http.MethodGet, outlet+"/menu", nil)
	version := menuItem(t, latest, itemID)["version"]
	want(t, owner.DoWith(http.MethodPatch, itemPath, map[string]any{"descriptionI18n": map[string]string{"te": "chilled beer"}}, ifMatch(version)),
		http.StatusBadRequest, "RESTRICTED_TERM")

	// Categories can be renamed, translated and hidden with their version.
	catPath := outlet + "/menu-categories/" + catID
	want(t, owner.Do(http.MethodPatch, catPath, map[string]any{"name": "Grills"}), http.StatusPreconditionRequired)
	edited := owner.DoWith(http.MethodPatch, catPath, map[string]any{"name": "Grills", "nameI18n": map[string]string{"te": "గ్రిల్స్"}}, ifMatch(1))
	want(t, edited, http.StatusOK, `"name":"Grills"`, "గ్రిల్స్", `"version":2`, "Chicken Tikka")
	want(t, owner.DoWith(http.MethodPatch, catPath, map[string]any{"isActive": false}, ifMatch(1)), http.StatusPreconditionFailed)
	want(t, owner.DoWith(http.MethodPatch, catPath, map[string]any{"name": "Biryani"}, etag(t, edited)), http.StatusConflict, "DUPLICATE")
	want(t, public.Do(http.MethodGet, menuPath, nil), http.StatusOK, "గ్రిల్స్")
	want(t, owner.DoWith(http.MethodPatch, catPath, map[string]any{"isActive": false}, etag(t, edited)), http.StatusOK, `"isActive":false`)
	if hidden := public.Do(http.MethodGet, menuPath, nil); hidden.Code != http.StatusOK || strings.Contains(hidden.Body.String(), "Grills") {
		t.Fatalf("hidden category is still public: %s", hidden.Body)
	}
	want(t, owner.Do(http.MethodPatch, outlet+"/menu-categories/"+rid, nil), http.StatusPreconditionRequired)
	want(t, owner.DoWith(http.MethodPatch, outlet+"/menu-categories/"+rid, map[string]any{"name": "X"}, ifMatch(1)), http.StatusNotFound)

	// Staff with menu rights edit categories too; staff without them cannot.
	staff := e.partner(staffPhone)
	staffID := e.scalar(`SELECT id::text FROM users WHERE phone_e164 = $1`, staffPhone)
	roleID := e.scalar(`INSERT INTO user_roles (id, user_id, role, restaurant_id) VALUES (gen_random_uuid(), $1, 'RESTAURANT_STAFF', $2) RETURNING id::text`, staffID, rid)
	e.exec(`INSERT INTO restaurant_users (id, restaurant_id, user_id, role, user_role_id) VALUES (gen_random_uuid(), $1, $2, 'RESTAURANT_STAFF', $3)`, rid, staffID, roleID)
	want(t, staff.DoWith(http.MethodPatch, catPath, map[string]any{"isActive": true}, ifMatch(3)), http.StatusForbidden)
	e.exec(`UPDATE restaurant_users SET permissions = '{MENU_EDIT}' WHERE user_id = $1`, staffID)
	want(t, staff.DoWith(http.MethodPatch, catPath, map[string]any{"isActive": true}, ifMatch(3)), http.StatusOK, `"isActive":true`)
	staffPhoto := e.mediaUpload(staff, "MENU_IMAGE")
	staffItem := owner.Do(http.MethodGet, outlet+"/menu", nil)
	want(t, staff.DoWith(http.MethodPatch, itemPath, map[string]any{"imageFileId": staffPhoto}, ifMatch(menuItem(t, staffItem, itemID)["version"])),
		http.StatusOK, `"id":"`+staffPhoto+`"`)

	// Add-on groups and add-ons take Telugu names.
	want(t, owner.Do(http.MethodPost, outlet+"/addon-groups", map[string]any{
		"name": "Dips", "nameI18n": map[string]string{"te": "డిప్స్"}, "minSelect": 0, "maxSelect": 1,
		"addons": []map[string]any{{"name": "Mint chutney", "nameI18n": map[string]string{"te": "పుదీనా చట్నీ"}, "price": inr(1000), "vegType": "VEG"}},
	}), http.StatusCreated, "డిప్స్", "పుదీనా చట్నీ")
}

func TestRestaurantLogoAndCover(t *testing.T) {
	e := newPartnerEnv(t)
	rid := e.scalar(`SELECT id::text FROM restaurants WHERE name = 'Demo Biryani House'`)
	outlet := "/api/v1/partner/restaurants/" + rid
	owner := e.partner(biryaniOwner)
	public := e.Client(apptest.CustomerHost)
	card := func() map[string]any {
		t.Helper()
		res := public.Do(http.MethodGet, "/api/v1/public/restaurants?lat=16.7488&lng=78.0035", nil)
		want(t, res, http.StatusOK)
		for _, it := range res.JSON["items"].([]any) {
			if c := it.(map[string]any); c["id"] == rid {
				return c
			}
		}
		t.Fatalf("no card for %s: %s", rid, res.Body)
		return nil
	}
	imageID := func(v any) any {
		if m, ok := v.(map[string]any); ok {
			return m["id"]
		}
		return nil
	}

	got := owner.Do(http.MethodGet, outlet, nil)
	want(t, got, http.StatusOK, `"logo":null`, `"cover":null`)
	if card()["image"] != nil {
		t.Fatal("card has an image before any was set")
	}
	logo := e.mediaUpload(owner, "RESTAURANT_LOGO")
	cover := e.mediaUpload(owner, "RESTAURANT_COVER")
	want(t, owner.DoWith(http.MethodPatch, outlet, map[string]any{"logoFileId": cover}, etag(t, got)), http.StatusBadRequest, "WRONG_PURPOSE")
	want(t, owner.DoWith(http.MethodPatch, outlet, map[string]any{"coverFileId": e.mediaUpload(owner, "MENU_IMAGE")}, etag(t, got)),
		http.StatusBadRequest, "WRONG_PURPOSE")

	// The logo stands in on the card until there is a cover.
	withLogo := owner.DoWith(http.MethodPatch, outlet, map[string]any{"logoFileId": logo, "nameI18n": map[string]string{"te": "బిర్యానీ హౌస్"}}, etag(t, got))
	want(t, withLogo, http.StatusOK, `"id":"`+logo+`"`, "/media/restaurant_logo/", "బిర్యానీ హౌస్", `"cover":null`)
	if c := card(); imageID(c["image"]) != logo || c["nameI18n"].(map[string]any)["te"] != "బిర్యానీ హౌస్" {
		t.Fatalf("card = %v", c)
	}
	withCover := owner.DoWith(http.MethodPatch, outlet, map[string]any{"coverFileId": cover}, etag(t, withLogo))
	want(t, withCover, http.StatusOK, `"id":"`+logo+`"`, `"id":"`+cover+`"`)
	if imageID(card()["image"]) != cover {
		t.Fatal("card does not show the cover")
	}
	detail := public.Do(http.MethodGet, "/api/v1/public/restaurants/"+rid, nil)
	want(t, detail, http.StatusOK)
	if imageID(detail.JSON["image"]) != cover || imageID(detail.JSON["logo"]) != logo || imageID(detail.JSON["cover"]) != cover {
		t.Fatalf("detail images: %s", detail.Body)
	}

	// The owner list and the admin views show the same.
	want(t, owner.Do(http.MethodGet, "/api/v1/partner/restaurants", nil), http.StatusOK, `"id":"`+cover+`"`)
	a := e.admin()
	want(t, a.Do(http.MethodGet, "/api/v1/admin/restaurants/"+rid, nil), http.StatusOK, `"id":"`+logo+`"`, `"id":"`+cover+`"`, "బిర్యానీ హౌస్")
	want(t, a.Do(http.MethodGet, "/api/v1/admin/restaurants?status=ACTIVE", nil), http.StatusOK, `"id":"`+cover+`"`)

	// Null removes one image and leaves the other.
	noLogo := owner.DoWith(http.MethodPatch, outlet, map[string]any{"logoFileId": nil}, etag(t, withCover))
	want(t, noLogo, http.StatusOK, `"logo":null`, `"id":"`+cover+`"`)

	// Staff, even with menu rights, cannot change the profile images.
	staff := e.partner(staffPhone)
	staffID := e.scalar(`SELECT id::text FROM users WHERE phone_e164 = $1`, staffPhone)
	roleID := e.scalar(`INSERT INTO user_roles (id, user_id, role, restaurant_id) VALUES (gen_random_uuid(), $1, 'RESTAURANT_STAFF', $2) RETURNING id::text`, staffID, rid)
	e.exec(`INSERT INTO restaurant_users (id, restaurant_id, user_id, role, user_role_id, permissions) VALUES (gen_random_uuid(), $1, $2, 'RESTAURANT_STAFF', $3, '{MENU_EDIT}')`, rid, staffID, roleID)
	want(t, staff.DoWith(http.MethodPatch, outlet, map[string]any{"logoFileId": e.mediaUpload(staff, "RESTAURANT_LOGO")}, etag(t, noLogo)),
		http.StatusForbidden)

	// An applicant sets a Telugu name and a logo while onboarding, but not someone else's file.
	p := e.partner(applicantPhone)
	app := application(false)
	app["nameI18n"] = map[string]string{"te": "కొత్త హోటల్"}
	created := p.Do(http.MethodPost, "/api/v1/partner/restaurant-applications", app)
	want(t, created, http.StatusCreated, "కొత్త హోటల్", `"logo":null`)
	appPath := "/api/v1/partner/restaurant-applications/" + created.JSON["restaurantId"].(string)
	want(t, p.DoWith(http.MethodPatch, appPath, map[string]any{"logoFileId": logo}, etag(t, created)), http.StatusBadRequest, "NOT_FOUND")
	appLogo := e.mediaUpload(p, "RESTAURANT_LOGO")
	want(t, p.DoWith(http.MethodPatch, appPath, map[string]any{"logoFileId": appLogo}, etag(t, created)), http.StatusOK, `"id":"`+appLogo+`"`, "కొత్త హోటల్")
}
