import { useTranslation } from '@rovo/i18n';

/** A name in the current UI language when the server has one, else the canonical name. */
export function localName(
  name: string,
  nameI18n: Record<string, string> | undefined,
  lang: string,
): string {
  return nameI18n?.[lang] ?? nameI18n?.[lang.split('-')[0] ?? ''] ?? name;
}

export function useLocalName() {
  const { i18n } = useTranslation();
  const lang = i18n.language ?? 'en';
  return (name: string, nameI18n?: Record<string, string>) => localName(name, nameI18n, lang);
}
