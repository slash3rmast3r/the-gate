import { FormEvent, useCallback, useEffect, useState } from "react";
import { api } from "../lib/api";
import { useI18n } from "../i18n/I18nProvider";

const PAGE_SIZE = 25;

export default function Audit() {
  const { t } = useI18n();
  const [rows, setRows] = useState<any[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [offset, setOffset] = useState(0);
  const [actor, setActor] = useState("");
  const [action, setAction] = useState("");
  const [actorInput, setActorInput] = useState("");
  const [actionInput, setActionInput] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const data = await api.audit({
        limit: PAGE_SIZE,
        offset,
        actor: actor || undefined,
        action: action || undefined,
      });
      setRows(Array.isArray(data) ? data : []);
    } catch (e: any) {
      setError(e.message);
      setRows([]);
    } finally {
      setLoading(false);
    }
  }, [offset, actor, action]);

  useEffect(() => {
    load();
  }, [load]);

  function applyFilters(e: FormEvent) {
    e.preventDefault();
    setOffset(0);
    setActor(actorInput.trim());
    setAction(actionInput.trim());
  }

  function clearFilters() {
    setActorInput("");
    setActionInput("");
    setActor("");
    setAction("");
    setOffset(0);
  }

  const canPrev = offset > 0;
  const canNext = rows.length >= PAGE_SIZE;

  return (
    <>
      <div className="topbar">
        <div>
          <h1>{t("audit.title")}</h1>
          <p>{t("audit.description")}</p>
        </div>
      </div>
      {error && <div className="error">{error}</div>}
      <form className="panel form" style={{ marginBottom: 18, maxWidth: 720 }} onSubmit={applyFilters}>
        <div className="row" style={{ alignItems: "end" }}>
          <label style={{ flex: 1 }}>
            {t("audit.actor")}
            <input value={actorInput} onChange={(e) => setActorInput(e.target.value)} placeholder={t("audit.filterPlaceholder")} />
          </label>
          <label style={{ flex: 1 }}>
            {t("audit.action")}
            <input value={actionInput} onChange={(e) => setActionInput(e.target.value)} placeholder={t("audit.filterPlaceholder")} />
          </label>
          <button className="btn primary" type="submit" disabled={loading}>
            {t("audit.applyFilters")}
          </button>
          <button className="btn" type="button" onClick={clearFilters} disabled={loading}>
            {t("audit.clearFilters")}
          </button>
        </div>
      </form>
      <div className="panel">
        {loading && rows.length === 0 ? (
          <div className="empty">{t("common.loading")}</div>
        ) : rows.length === 0 ? (
          <div className="empty">{t("audit.noEvents")}</div>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>{t("audit.when")}</th>
                <th>{t("audit.actor")}</th>
                <th>{t("audit.action")}</th>
                <th>{t("audit.target")}</th>
                <th>{t("audit.detail")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.id ?? `${r.created_at}-${r.actor}-${r.action}`}>
                  <td className="mono">{r.created_at}</td>
                  <td>{r.actor}</td>
                  <td>{r.action}</td>
                  <td className="mono">{r.target}</td>
                  <td>{r.detail}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <div className="row" style={{ marginTop: 16, justifyContent: "space-between" }}>
          <span style={{ color: "var(--muted)", fontSize: "0.9rem" }}>
            {t("audit.showing")} {offset + 1}–{offset + rows.length}
          </span>
          <div className="row">
            <button className="btn" type="button" disabled={!canPrev || loading} onClick={() => setOffset((o) => Math.max(0, o - PAGE_SIZE))}>
              {t("audit.prev")}
            </button>
            <button className="btn" type="button" disabled={!canNext || loading} onClick={() => setOffset((o) => o + PAGE_SIZE)}>
              {t("audit.next")}
            </button>
          </div>
        </div>
      </div>
    </>
  );
}