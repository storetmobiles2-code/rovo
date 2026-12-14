import { useTranslation } from '@rovo/i18n';

/** A name in the current UI language when the server has one, else the canonical name. */
export function localName(
  name: string,
  nameI18n: Record<string, string> | undefined,
  lang: string,
): string {
  return nameI18n?.[lang] ?? nameI18n?.[lang.split('-')[0] ?? ''] ?? name;
}

/**
 * The other-script name shown under the main one on cards (CUS-DISC-001: name plus its
 * secondary-script name), or undefined when there is none or it is the same.
 */
export function secondaryName(
  name: string,
  nameI18n: Record<string, string> | undefined,
  lang: string,
): string | undefined {
  const main = localName(name, nameI18n, lang);
  const other = lang.startsWith('te') ? name : nameI18n?.te;
  return other && other !== main ? other : undefined;
}

export function useLocalName() {
  const { i18n } = useTranslation();
  const lang = i18n.language ?? 'en';
  return (name: string, nameI18n?: Record<string, string>) => localName(name, nameI18n, lang);
}
