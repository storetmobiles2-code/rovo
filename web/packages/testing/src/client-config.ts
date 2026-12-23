import type { ClientConfig } from '@rovo/api-client';

/** `GET /config/client` with every contact filled in. The values are test data, not real contacts. */
export function clientConfig(over: Partial<ClientConfig> = {}): ClientConfig {
  return {
    cities: [],
    minVersions: {},
    features: { cashOnDelivery: true, onlinePayment: false },
    tileStyleUrl: null,
    pushVapidPublicKey: null,
    support: {
      phone: '+910000000000',
      whatsapp: '+910000000001',
      email: 'help@example.com',
      hours: '9 am to 11 pm',
    },
    company: {
      legalName: 'Test Company',
      address: 'Test address',
      cin: null,
      gstin: null,
      fssaiLicenseNo: '00000000000000',
    },
    grievanceOfficer: {
      name: 'Test Officer',
      designation: 'Grievance Officer',
      phone: '+910000000002',
      email: 'grievance@example.com',
    },
    legalLinks: {
      privacy: 'https://app.example.com/legal/privacy',
      terms: 'https://app.example.com/legal/terms',
      refunds: 'https://app.example.com/legal/refunds',
      deleteAccount: 'https://app.example.com/legal/delete-account',
      contact: 'https://app.example.com/legal/contact',
    },
    ...over,
  };
}
