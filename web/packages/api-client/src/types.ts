import type { components, operations, paths } from './schema';

/** JSON body of a 2xx response for `path` + `method`, derived from the OpenAPI contract. */
type Json<R> = R extends { content: { 'application/json': infer B } } ? B : never;
type Responses<P extends keyof paths, M extends keyof paths[P]> = paths[P][M] extends {
  responses: infer R;
}
  ? R
  : never;
export type SuccessBody<P extends keyof paths, M extends keyof paths[P]> = {
  [S in keyof Responses<P, M>]: S extends 200 | 201 | 202 ? Json<Responses<P, M>[S]> : never;
}[keyof Responses<P, M>];

export type RequestBody<P extends keyof paths, M extends keyof paths[P]> = paths[P][M] extends {
  requestBody?: { content: { 'application/json': infer B } };
}
  ? B
  : never;

export type Me = SuccessBody<'/me', 'get'>;
export type RoleName = NonNullable<components['schemas']['Role']>;
export type OtpChallenge = SuccessBody<'/auth/otp/request', 'post'>;
export type OtpVerifyResult = SuccessBody<'/auth/otp/verify', 'post'>;
export type AdminMfaChallenge = SuccessBody<'/auth/admin/login', 'post'>;

type Schemas = components['schemas'];

// Restaurant onboarding, outlet and menu (partner host) — doc 05 §3, E04.
export type PartnerRestaurant = Schemas['PartnerRestaurant'];
export type RestaurantStatus = Schemas['RestaurantStatus'];
export type ApplicationCreated = Schemas['ApplicationCreated'];
export type ApplicationInput = RequestBody<'/partner/restaurant-applications', 'post'>;
export type ApplicationPatch = RequestBody<
  '/partner/restaurant-applications/{restaurantId}',
  'patch'
>;
export type KycDocument = Schemas['KycDocument'];
export type KycDocType = Schemas['KycDocType'];
export type UploadTicket = Schemas['UploadTicket'];
export type UploadedFile = Schemas['UploadedFile'];
export type OperatingDay = Schemas['OperatingDay'];
export type PartnerMenu = Schemas['Menu'];
export type MenuCategory = Schemas['MenuCategory'];
export type MenuItem = Schemas['MenuItem'];
export type MenuItemInput = RequestBody<'/partner/restaurants/{restaurantId}/menu-items', 'post'>;
export type MenuItemPatch = Schemas['MenuItemPatch'];
export type VegType = Schemas['VegType'];
export type City = Schemas['City'];
export type ClientConfig = Schemas['ClientConfig'];
export type Locality = Schemas['Locality'];
export type Cuisine = Schemas['Cuisine'];

// Customer discovery, menu and cart quote (customer host) — doc 04, E17.
export type RestaurantCard = Schemas['RestaurantCard'];
export type RestaurantDetail = Schemas['RestaurantDetail'];
export type RestaurantList = SuccessBody<'/public/restaurants', 'get'>;
export type SearchResults = SuccessBody<'/public/search', 'get'>;
export type Serviceability = Schemas['Serviceability'];
export type PublicMenu = Schemas['Menu'];
export type ItemVariant = Schemas['ItemVariant'];
export type AddonGroup = Schemas['AddonGroup'];
export type Addon = Schemas['Addon'];
export type QuoteRequest = Schemas['QuoteRequest'];
export type QuoteLineInput = Schemas['QuoteLineInput'];
export type Quote = Schemas['Quote'];
export type QuoteIssue = Schemas['QuoteIssue'];
export type LatLng = Schemas['LatLng'];

// Saved addresses and the area waitlist (customer host) — CUS-ADDR, C-04.
export type Address = Schemas['Address'];
export type AddressInput = Schemas['CreateAddressRequest'];
export type SavedAddress = SuccessBody<'/me/addresses', 'post'>;
export type WaitlistRequest = RequestBody<'/public/waitlist', 'post'>;

// Admin restaurant review (admin host) — doc 07 §7.
export type AdminRestaurant = Schemas['AdminRestaurant'];

// Admin geography (admin host) — doc 16 §8-9, E03-S01.
export type AdminCity = Schemas['AdminCity'];
export type AdminLocality = Schemas['AdminLocality'];
export type AdminZone = Schemas['AdminZone'];
export type OutletChange = Schemas['OutletChange'];
export type CityPatch = RequestBody<'/admin/cities/{id}', 'patch'>;
export type LocalityCreate = RequestBody<'/admin/localities', 'post'>;
export type LocalityPatch = RequestBody<'/admin/localities/{id}', 'patch'>;
export type ZoneCreate = RequestBody<'/admin/zones', 'post'>;
export type ZoneUpdate = RequestBody<'/admin/zones/{id}', 'put'>;
export type ZonePause = RequestBody<'/admin/zones/{id}/pause', 'post'>;

// Orders (customer and restaurant hosts) — doc 13, E18/E19.
export type Order = Schemas['Order'];
export type OrderSummary = Schemas['OrderSummary'];
export type OrderStatus = Schemas['OrderStatus'];
export type CreateOrderRequest = Schemas['CreateOrderRequest'];
export type CreateOrderResponse = Schemas['CreateOrderResponse'];
export type PartnerOrder = Schemas['PartnerOrder'];
export type PartnerOrderView = NonNullable<
  NonNullable<operations['listPartnerOrders']['parameters']['query']>['view']
>;
export type RejectOrderRequest = RequestBody<
  '/partner/restaurants/{restaurantId}/orders/{orderId}/reject',
  'post'
>;

// Riders and deliveries (rider and admin hosts) — doc 06, doc 13 §4, launch plan step 3.
export type RiderProfile = Schemas['RiderProfile'];
export type RiderAvailability = Schemas['RiderAvailability'];
export type RiderStatus = Schemas['RiderProfile']['status'];
export type VehicleType = Schemas['RiderProfile']['vehicleType'];
export type RiderApplicationInput = RequestBody<'/rider/applications', 'post'>;
export type RiderApplicationResult = Schemas['RiderApplicationResult'];
export type RiderDocType = Schemas['RiderDocType'];
export type RiderDocument = Schemas['RiderDocument'];
export type RiderDocuments = Schemas['RiderDocuments'];
export type RiderDocumentRequirement = Schemas['RiderDocumentRequirement'];
export type RiderCash = Schemas['RiderCash'];
export type RiderDelivery = Schemas['RiderDelivery'];
export type DeliveryStatus = Schemas['DeliveryStatus'];
export type DeliveredRequest = Schemas['DeliveredRequest'];
export type AdminDelivery = Schemas['AdminDelivery'];
export type Money = Schemas['Money'];

// Admin order board and daily cash report — launch plan step 4.
export type AdminOrderRow = Schemas['AdminOrderRow'];
export type AdminOrder = Schemas['AdminOrder'];
export type AdminOrderResult = Schemas['AdminOrderResult'];
export type FaultParty = Schemas['FaultParty'];
export type UndeliverableRequest = Schemas['UndeliverableRequest'];
export type AdminOrderView = NonNullable<
  NonNullable<operations['adminListOrders']['parameters']['query']>['view']
>;
export type DailyCashReport = Schemas['DailyCashReport'];
export type OtpChannel = RequestBody<'/auth/otp/request', 'post'>['channel'];
export type RiderHistoryPage = Schemas['RiderHistoryPage'];
export type RiderHistoryItem = RiderHistoryPage['items'][number];
