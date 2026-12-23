import type { DailyCashReport } from '@rovo/api-client';

/** Today's date in India as YYYY-MM-DD (every launch city is on IST). */
export function todayInIndia(now = new Date()): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Kolkata' }).format(now);
}

type Translate = (key: string) => string;

const rupees = (paise: number) => (paise / 100).toFixed(2);

function csvCell(v: string | number): string {
  const s = String(v);
  // Quote everything and neutralise spreadsheet formulas in names.
  const safe = /^[=+\-@]/.test(s) ? `'${s}` : s;
  return `"${safe.replace(/"/g, '""')}"`;
}

/** Builds the report as CSV (amounts in rupees) for the weekly payout sheet. */
export function reportCsv(r: DailyCashReport, t: Translate): string {
  const rows: (string | number)[][] = [
    [
      t('admin:cashReport.csv.restaurant'),
      t('admin:cashReport.columns.delivered'),
      t('admin:cashReport.columns.foodValue'),
      t('admin:cashReport.columns.commission'),
      t('admin:cashReport.columns.compensated'),
      t('admin:cashReport.columns.compensation'),
      t('admin:cashReport.columns.owed'),
    ],
    ...r.restaurants.map((x) => [
      x.name,
      x.delivered,
      rupees(x.foodValue.amountPaise),
      rupees(x.commission.amountPaise),
      x.compensated,
      rupees(x.compensation.amountPaise),
      rupees(x.owed.amountPaise),
    ]),
    [],
    [
      t('admin:cashReport.csv.partner'),
      t('admin:cashReport.columns.deliveries'),
      t('admin:cashReport.columns.collected'),
      t('admin:cashReport.columns.handedIn'),
      t('admin:cashReport.columns.inHandNow'),
    ],
    ...r.riders.map((x) => [
      x.name,
      x.deliveries,
      rupees(x.codCollected.amountPaise),
      rupees(x.handedIn.amountPaise),
      rupees(x.cashInHand.amountPaise),
    ]),
  ];
  return rows.map((row) => row.map(csvCell).join(',')).join('\r\n') + '\r\n';
}

export function downloadCsv(r: DailyCashReport, t: Translate) {
  const blob = new Blob(['\uFEFF' + reportCsv(r, t)], { type: 'text/csv;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `rovo-cash-${r.date}.csv`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}
