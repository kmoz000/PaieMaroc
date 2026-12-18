// Human name of a printer queue. CUPS/IPP queue names mangle the printer
// address (« _192_168_1_133 »); only the label changes, the raw name is what
// the backend receives.
export function printerDisplayName(name: string): string {
  const raw = name.trim();
  const ip = /^_*(\d{1,3})_(\d{1,3})_(\d{1,3})_(\d{1,3})$/.exec(raw);
  if (ip) return ip.slice(1).join(".");
  const cleaned = raw.replace(/^_+/, "").replace(/_+/g, " ").trim();
  return cleaned || raw;
}
