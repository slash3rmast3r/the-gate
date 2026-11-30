import { useEffect, useState } from "react";
import { api } from "../lib/api";
import { useI18n } from "../i18n/I18nProvider";
import { useCanWrite } from "../lib/session";

export default function Decisions() {
  const { t } = useI18n();
  const canWrite = useCanWrite();
  const [rows, setRows] = useState<any[]>([]);
  const [warning, setWarning] = useState("");
  const [error, setError] = useState("");
  const [busyAll, setBusyAll] = useState(false);

  function load() {
    api
      .decisions()
      .then((d) => {
        setRows(d.decisions || []);
        setWarning(d.warning || "");
      })
      .catch((e) => setError(e.message));
  }

  useEffect(() => {
    load();
  }, []);

  async function unblockAll() {
    if (!window.confirm(t("decisions.unblockAllConfirm"))) return;
    setBusyAll(true);
    setError("");
    try {
      await api.deleteDecision({ all: true });
      load();
    } catch (e: any) {
      setError(e.message || String(e));
    } finally {
      setBusyAll(false);
    }
  }

  return (
    <>
      <div className="topbar">
        <div>
          <h1>{t("decisions.title")}</h1>
          <p>{t("decisions.description")}</p>
        </div>
        {canWrite && rows.length > 0 && (
          <button className="btn" disabled={busyAll} onClick={unblockAll}>
            {busyAll ? t("decisions.unblocking") : t("decisions.unblockAll")}
          </button>
        )}
      </div>
      {error && <div className="error">{error}</div>}
      {warning && <div className="error" style={{ background: "rgba(180,83,9,.08)", color: "var(--warn)" }}>{warning}</div>}
      <div className="panel">
        {rows.length === 0 ? (
          <div className="empty">{t("decisions.noActive")}</div>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>{t("decisions.type")}</th>
                <th>{t("decisions.scope")}</th>
                <th>{t("decisions.value")}</th>
                <th>{t("decisions.reason")}</th>
                <th>{t("decisions.origin")}</th>
                <th>{t("decisions.until")}</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {rows.map((d, i) => (
                <tr key={i}>
                  <td>{d.type || d.Type}</td>
                  <td>{d.scope || d.Scope}</td>
                  <td className="mono">{d.value || d.Value}</td>
                  <td>{d.scenario || d.Scenario || d.reason}</td>
                  <td>{d.origin || d.Origin}</td>
                  <td className="mono">{d.until || d.Until || "—"}</td>
                  <td>
                    {canWrite && (
                      <button
                        className="btn"
                        onClick={() =>
                          api
                            .deleteDecision({
                              id: d.id || d.ID,
                              scope: d.scope || d.Scope,
                              value: d.value || d.Value,
                            })
                            .then(load)
                            .catch((e) => setError(e.message))
                        }
                      >
                        {t("decisions.unblock")}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  );
}
