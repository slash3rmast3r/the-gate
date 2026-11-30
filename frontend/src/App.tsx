import { Navigate, Route, Routes } from "react-router-dom";
import { useEffect, useState } from "react";
import { api } from "./lib/api";
import Login from "./pages/Login";
import Shell from "./components/Shell";
import Dashboard from "./pages/Dashboard";
import Applications from "./pages/Applications";
import { SessionProvider, SessionUser } from "./lib/session";
import AppLogs from "./pages/AppLogs";
import Decisions from "./pages/Decisions";
import AllowDeny from "./pages/AllowDeny";
import SecurityRules from "./pages/SecurityRules";
import Certificates from "./pages/Certificates";
import Traffic from "./pages/Traffic";
import Audit from "./pages/Audit";
import Settings from "./pages/Settings";
import { useI18n } from "./i18n/I18nProvider";

export default function App() {
  const { t } = useI18n();
  const [session, setSession] = useState<SessionUser | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    api
      .me()
      .then((m) => setSession({ username: m.username, role: m.role }))
      .catch(() => setSession(null))
      .finally(() => setLoading(false));
  }, []);

  if (loading) {
    return <div className="login-page">{t("common.loading")} The Gate...</div>;
  }

  if (!session) {
    return (
      <Login
        onSuccess={(u) => setSession({ username: u.username, role: u.role || "admin" })}
      />
    );
  }

  return (
    <SessionProvider user={session}>
      <Shell
        user={session.username}
        role={session.role}
        onLogout={async () => {
          await api.logout();
          setSession(null);
        }}
      >
        <Routes>
          <Route path="/" element={<Dashboard />} />
          <Route path="/applications" element={<Applications />} />
          <Route path="/apps/:id/logs" element={<AppLogs />} />
        <Route path="/allow-deny" element={<AllowDeny />} />
        <Route path="/rules" element={<SecurityRules />} />
        <Route path="/certificates" element={<Certificates />} />
        <Route path="/traffic" element={<Traffic />} />
        <Route path="/decisions" element={<Decisions />} />
        <Route path="/audit" element={<Audit />} />
        <Route path="/settings" element={<Settings />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </Shell>
    </SessionProvider>
  );
}