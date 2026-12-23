// Account, help and legal building blocks. A separate entry point so apps can keep it in lazy
// route chunks: import from '@rovo/shell/account', never from '@rovo/shell'.
export { useClientConfig } from './client-config';
export { CompanyDetails, LegalLinks, SupportContact, whatsappLink } from './contact';
export { DeleteAccount } from './delete-account';
export { HelpPanel } from './help';
export type { HelpPanelProps, HelpTopic } from './help';
export { PartnerAccount } from './partner-account';
export type { PartnerAccountProps } from './partner-account';
