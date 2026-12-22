import * as Dialog from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import type { ButtonHTMLAttributes, ReactNode } from "react";

export function Button({ className = "", variant = "secondary", ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary" | "danger" | "ghost" }) {
  return <button type="button" className={`button button-${variant} ${className}`} {...props} />;
}

export function Modal({ title, description, children, open, onOpenChange }: { title: string; description: string; children: ReactNode; open: boolean; onOpenChange: (open: boolean) => void }) {
  return <Dialog.Root open={open} onOpenChange={onOpenChange}>
    <Dialog.Portal><Dialog.Overlay className="modal-overlay" />
      <Dialog.Content className="modal">
        <div className="modal-heading"><Dialog.Title>{title}</Dialog.Title>
          <Dialog.Close asChild><Button variant="ghost" aria-label="Close dialog"><X size={19} /></Button></Dialog.Close></div>
        <Dialog.Description className="muted">{description}</Dialog.Description>{children}
      </Dialog.Content></Dialog.Portal>
  </Dialog.Root>;
}

export function Panel({ title, detail, action, children, className = "" }: { title: string; detail?: string; action?: ReactNode; children: ReactNode; className?: string }) {
  return <section className={`panel ${className}`}><div className="panel-header"><div><h2>{title}</h2>{detail && <p>{detail}</p>}</div>{action}</div>{children}</section>;
}

export function PageTitle({ title, detail, action }: { title: string; detail: string; action?: ReactNode }) {
  return <div className="page-heading"><div><h1>{title}</h1><p>{detail}</p></div>{action}</div>;
}

export function State({ label, tone }: { label: string; tone?: string }) {
  const color = tone || (/FILLED$|Connected|Ready|Active/.test(label) ? "good"
    : /REJECTED|FAILED|STOPPED|Disconnected/.test(label) ? "bad"
    : /UNKNOWN|RECONCILIATION|Paused|Consent/.test(label) ? "warn" : "neutral");
  const text = /^[A-Z_]+$/.test(label) ? label.toLowerCase().replaceAll("_", " ").replace(/^./, (x) => x.toUpperCase()) : label;
  return <span className={`state state-${label === "PARTIALLY_FILLED" ? "warn" : color}`}><span />{text}</span>;
}

export function Failure({ error }: { error: Error | null }) {
  return error ? <div className="failure" role="alert">{error.message}{"requestId" in error && typeof error.requestId === "string" && <small> Request {error.requestId}</small>}</div> : null;
}

export function Empty({ children }: { children: ReactNode }) { return <div className="empty">{children}</div>; }

export function Table({ columns, children }: { columns: string[]; children: ReactNode }) {
  return <div className="table-scroll"><table><thead><tr>{columns.map((column) => <th key={column} scope="col">{column}</th>)}</tr></thead><tbody>{children}</tbody></table></div>;
}
