import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { api, CertificateInfo } from "../lib/api";
import { useI18n } from "../i18n/I18nProvider";

function nearestCert(certs: CertificateInfo[]): CertificateInfo | null {
  if (!certs.length) return null;
  return [...certs].sort((a, b) => (a.days_left ?? 9999) - (b.days_left ?? 9999))[0];
}

function formatWhen(iso?: string) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { dateStyle: "short", timeStyle: "medium" });
}

export default function Dashboard() {
  const { t } = useI18n();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [health, setHealth] = useState<{ status?: string } | null>(null);
  const [dash, setDash] = useState<{
    applications_total?: number;
    applications_enabled?: number;
    active_decisions?: number;
    product?: string;
    version?: string;
  } | null>(null);
  const [prot, setProt] = useState<Record<string, unknown> | null>(null);
  const [nearest, setNearest] = useState<CertificateInfo | null>(null);
  const [decisionCount, setDecisionCount] = useState<number | null>(null);
  const [audit, setAudit] = useState<any[]>([]);

  useEffect(() => {
    setLoading(true);
    setError("");
    // allSettled, not all: these six sources are independent, and with
    // Promise.all a single failure blanked every card. An unreadable
    // acme.json made the API look down and the version unknown, while both
    // were answering fine. Each card now shows what it received, and the
    // banner names the source that failed instead of a bare error.
    Promise.allSettled([
      api.health(),
      api.dashboard(),
      api.protectionsStatus(),
      api.certificates(),
      api.decisions(),
      api.audit({ limit: 5 }),
    ])
      .then(([h, d, p, c, dec, aud]) => {
        const failures: string[] = [];
        const note = (label: string, r: PromiseSettledResult<unknown>) => {
          if (r.status === "rejected") {
            const reason = r.reason instanceof Error ? r.reason.message : String(r.reason);
            failures.push(`${label}: ${reason}`);
          }
        };
        note("health", h);
        note("dashboard", d);
        note("protections", p);
        note("certificates", c);
        note("decisions", dec);
        note("audit", aud);

        if (h.status === "fulfilled") setHealth(h.value);
        if (d.status === "fulfilled") setDash(d.value);
        if (p.status === "fulfilled") setProt(p.value);
        if (c.status === "fulfilled") setNearest(nearestCert(c.value.certificates || []));
        const activeFromDash = d.status === "fulfilled" ? d.value.active_decisions : undefined;
        if (typeof activeFromDash === "number") {
          setDecisionCount(activeFromDash);
        } else if (dec.status === "fulfilled") {
          setDecisionCount((dec.value.decisions || []).length);
        }
        if (aud.status === "fulfilled") {
          const v = aud.value;
          setAudit(Array.isArray(v) ? v : (v as { items?: any[] })?.items || []);
        }
        setError(failures.join(" · "));
      })
      .finally(() => setLoading(false));
  }, []);

  const statusOk = health?.status === "ok" || health?.status === "healthy";
  const protLines = useMemo(() => {
    if (!prot) return [];
    const out: string[] = [];
    if (prot.waf_engine) out.push(`${t("dashboard.protWaf")}: ${String(prot.waf_engine)}`);
    if (typeof prot.oidc_admin === "boolean") {
      out.push(`${t("dashboard.protOidc")}: ${prot.oidc_admin ? t("settings.enabled") : t("settings.localOnly")}`);
    }
    if (prot.authentik_forward_url) out.push(String(prot.authentik_forward_url));
    return out.slice(0, 4);
  }, [prot, t]);

  return (
    <>
      <div className="topbar">
        <div>
          <h1>{t("dashboard.title")}</h1>
          <p>{t("dashboard.description")}</p>
        </div>
        <div className="row">
          <Link to="/applications" className="btn">
            {t("dashboard.viewApps")}
          </Link>
        </div>
      </div>
      {error && <div className="error">{error}</div>}
      <div className="stats" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(160px, 1fr))" }}>
        <div className="stat">
          <em>{t("dashboard.apiStatus")}</em>
          <strong style={{ fontSize: "1.15rem", color: statusOk ? "var(--ok)" : "var(--warn)" }}>
            {loading ? "…" : health?.status || "—"}
          </strong>
        </div>
        <div className="stat">
          <em>{t("dashboard.apps")}</em>
          <strong>
            {loading ? "…" : `${dash?.applications_enabled ?? 0}/${dash?.applications_total ?? 0}`}
          </strong>
        </div>
        <div className="stat">
          <em>{t("dashboard.decisions")}</em>
          <strong>{loading ? "…" : decisionCount ?? "—"}</strong>
        </div>
        <div className="stat">
          <em>{t("dashboard.certExpiry")}</em>
          <strong style={{ fontSize: "1.15rem" }}>
            {loading
              ? "…"
              : nearest
                ? `${nearest.days_left} ${t("certs.daysLeft")}`
                : "—"}
          </strong>
          {nearest && (
            <span className="mono" style={{ fontSize: "0.8rem", color: "var(--muted)" }}>
              {nearest.main || nearest.domains?.[0]}
            </span>
          )}
        </div>
        <div className="stat">
          <em>{t("dashboard.version")}</em>
          <strong style={{ fontSize: "1.1rem" }}>{loading ? "…" : dash?.version || "—"}</strong>
        </div>
      </div>

      <div className="grid" style={{ marginBottom: 18 }}>
        <article className="card">
          <header>
            <h3>{t("dashboard.protections")}</h3>
            <span className={`badge ${statusOk ? "" : "off"}`}>{health?.status || "…"}</span>
          </header>
          {protLines.length === 0 ? (
            <p style={{ margin: 0, color: "var(--muted)" }}>{loading ? t("common.loading") : "—"}</p>
          ) : (
            <ul style={{ margin: 0, paddingLeft: 18, color: "var(--muted)", lineHeight: 1.55, fontSize: "0.9rem" }}>
              {protLines.map((line) => (
                <li key={line} className="mono" style={{ wordBreak: "break-all" }}>
                  {line}
                </li>
              ))}
            </ul>
          )}
          <Link to="/settings" className="btn" style={{ alignSelf: "start" }}>
            {t("dashboard.openSettings")}
          </Link>
        </article>

        <article className="card">
          <header>
            <h3>{t("dashboard.recentAudit")}</h3>
            <Link to="/audit" style={{ fontSize: "0.85rem", textDecoration: "underline" }}>
              {t("dashboard.viewAll")}
            </Link>
          </header>
          {audit.length === 0 ? (
            <p style={{ margin: 0, color: "var(--muted)" }}>{t("audit.noEvents")}</p>
          ) : (
            <div className="table-wrap compact">
              <table className="table" style={{ fontSize: "0.85rem" }}>
                <thead>
                  <tr>
                    <th style={{ width: "42%" }}>{t("audit.when")}</th>
                    <th style={{ width: "36%" }}>{t("audit.action")}</th>
                    <th style={{ width: "22%" }}>{t("audit.actor")}</th>
                  </tr>
                </thead>
                <tbody>
                  {audit.map((r) => (
                    <tr key={r.id}>
                      <td className="mono" title={r.created_at}>
                        {formatWhen(r.created_at)}
                      </td>
                      <td title={r.action}>{r.action}</td>
                      <td title={r.actor}>{r.actor}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </article>
      </div>
    </>
  );
}