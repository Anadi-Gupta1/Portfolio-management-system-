export function money(value: string | number | undefined, signed = false) {
  if (value === undefined) return "—";
  return new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", maximumFractionDigits: 2, signDisplay: signed ? "exceptZero" : "auto" }).format(Number(value));
}
export function quantity(value: string | undefined | null) {
  if (value == null) return "—";
  return value.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "");
}
export function timestamp(value: string | undefined | null, zone = "Asia/Kolkata") {
  if (!value) return "—";
  return new Intl.DateTimeFormat("en-IN", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", timeZone: zone, hour12: false }).format(new Date(value));
}
export function latency(value: number | null | undefined) { return value == null ? "—" : `${value.toFixed(1)} ms`; }
export function csv(name: string, fields: string[], rows: (string | number | null | undefined)[][]) {
  const escape = (value: string | number | null | undefined) => {
    let t = value == null ? "" : String(value);
    if (/^[\s]*[=+@-]|^[\t\r\n]/.test(t) && !/^[+-]?\d+(\.\d+)?$/.test(t)) t = "'" + t;
    return '"' + t.replaceAll('"', '""') + '"';
  };
  const uri = URL.createObjectURL(new Blob([[fields, ...rows].map((row) => row.map(escape).join(",")).join("\r\n")], { type: "text/csv;charset=utf-8" }));
  const link = document.createElement("a");
  link.href = uri;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(uri), 1000);
}
