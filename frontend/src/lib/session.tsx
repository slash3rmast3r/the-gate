import { createContext, ReactNode, useContext } from "react";

export type SessionUser = {
  username: string;
  role?: string;
};

const SessionContext = createContext<SessionUser | null>(null);

export function SessionProvider({ user, children }: { user: SessionUser; children: ReactNode }) {
  return <SessionContext.Provider value={user}>{children}</SessionContext.Provider>;
}

export function useSession() {
  return useContext(SessionContext);
}

export function useCanWrite() {
  const s = useSession();
  // Explicit viewer is read-only; missing role is treated as admin for local sessions.
  return s?.role !== "viewer";
}