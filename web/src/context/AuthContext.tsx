import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { AUTH_EVENT, api, clearTokens, getAccessToken } from "../lib/api";
import type { Entitlements, Tenant, User } from "../lib/types";

interface AuthContextValue {
  user: User | null;
  tenant: Tenant | null;
  entitlements: Entitlements | null;
  loading: boolean;
  isAdmin: boolean;
  isPlatformAdmin: boolean;
  login: (email: string, password: string, totpCode?: string) => Promise<void>;
  register: (input: { organization_name: string; name: string; email: string; password: string; timezone?: string }) => Promise<void>;
  acceptInvite: (input: { token: string; name: string; password: string }) => Promise<void>;
  logout: () => Promise<void>;
  reload: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [tenant, setTenant] = useState<Tenant | null>(null);
  const [entitlements, setEntitlements] = useState<Entitlements | null>(null);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    if (!getAccessToken()) {
      setLoading(false);
      return;
    }
    try {
      const res = await api.get<{ session: { user: User; tenant: Tenant; entitlements: Entitlements } }>("/auth/me");
      setUser(res.data.session.user);
      setTenant(res.data.session.tenant);
      setEntitlements(res.data.session.entitlements);
    } catch {
      clearTokens();
      setUser(null);
      setTenant(null);
      setEntitlements(null);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    const handler = () => {
      setUser(null);
      setTenant(null);
      setEntitlements(null);
    };
    window.addEventListener(AUTH_EVENT, handler);
    return () => window.removeEventListener(AUTH_EVENT, handler);
  }, []);

  const login = useCallback(async (email: string, password: string, totpCode?: string) => {
    const res = await api.login(email, password, totpCode);
    setUser(res.data.user);
    setTenant(res.data.tenant);
    setEntitlements(res.data.entitlements);
  }, []);

  const register = useCallback(
    async (input: { organization_name: string; name: string; email: string; password: string; timezone?: string }) => {
      const res = await api.register(input);
      setUser(res.data.user);
      setTenant(res.data.tenant);
      setEntitlements(res.data.entitlements);
    },
    [],
  );

  const acceptInvite = useCallback(async (input: { token: string; name: string; password: string }) => {
    const res = await api.acceptInvite(input);
    setUser(res.data.user);
    setTenant(res.data.tenant);
    setEntitlements(res.data.entitlements);
  }, []);

  const logout = useCallback(async () => {
    await api.logout();
    setUser(null);
    setTenant(null);
    setEntitlements(null);
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      tenant,
      entitlements,
      loading,
      isAdmin: user?.role === "owner" || user?.role === "admin" || user?.role === "platform_admin",
      isPlatformAdmin: user?.role === "platform_admin" || !!user?.platform_admin,
      login,
      register,
      acceptInvite,
      logout,
      reload: load,
    }),
    [user, tenant, entitlements, loading, login, register, acceptInvite, logout, load],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used within AuthProvider");
  return ctx;
}
