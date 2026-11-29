import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { AUTH_EVENT, api, clearTokens, getAccessToken } from "../lib/api";
import type { Entitlements, Tenant, User } from "../lib/types";

interface AuthContextValue {
  user: User | null;
  tenant: Tenant | null;
  entitlements: Entitlements | null;
  permissions: string[];
  loading: boolean;
  isAdmin: boolean;
  isPlatformAdmin: boolean;
  can: (permission: string) => boolean;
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
  const [permissions, setPermissions] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);

  const applySession = useCallback((session: { user: User; tenant: Tenant; entitlements: Entitlements; permissions?: string[] }) => {
    setUser(session.user);
    setTenant(session.tenant);
    setEntitlements(session.entitlements);
    setPermissions(session.permissions ?? []);
  }, []);

  const load = useCallback(async () => {
    if (!getAccessToken()) {
      setLoading(false);
      return;
    }
    try {
      const res = await api.get<{ session: { user: User; tenant: Tenant; entitlements: Entitlements; permissions?: string[] } }>("/auth/me");
      applySession(res.data.session);
    } catch {
      clearTokens();
      setUser(null);
      setTenant(null);
      setEntitlements(null);
      setPermissions([]);
    } finally {
      setLoading(false);
    }
  }, [applySession]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    const handler = () => {
      setUser(null);
      setTenant(null);
      setEntitlements(null);
      setPermissions([]);
    };
    window.addEventListener(AUTH_EVENT, handler);
    return () => window.removeEventListener(AUTH_EVENT, handler);
  }, []);

  const login = useCallback(async (email: string, password: string, totpCode?: string) => {
    const res = await api.login(email, password, totpCode);
    applySession(res.data);
  }, [applySession]);

  const register = useCallback(
    async (input: { organization_name: string; name: string; email: string; password: string; timezone?: string }) => {
      const res = await api.register(input);
      applySession(res.data);
    },
    [applySession],
  );

  const acceptInvite = useCallback(async (input: { token: string; name: string; password: string }) => {
    const res = await api.acceptInvite(input);
    applySession(res.data);
  }, [applySession]);

  const logout = useCallback(async () => {
    await api.logout();
    setUser(null);
    setTenant(null);
    setEntitlements(null);
    setPermissions([]);
  }, []);

  const isPlatformAdmin = user?.role === "platform_admin" || !!user?.platform_admin;
  const isAdmin = useMemo(() => {
    if (permissions.length > 0) return permissions.includes("*") || permissions.includes("users:manage");
    return user?.role === "owner" || user?.role === "admin" || user?.role === "platform_admin";
  }, [permissions, user]);

  const can = useCallback(
    (permission: string) => {
      if (permissions.length > 0) return permissions.includes("*") || permissions.includes(permission);
      return user?.role === "owner" || user?.role === "admin" || user?.role === "platform_admin";
    },
    [permissions, user],
  );

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      tenant,
      entitlements,
      permissions,
      loading,
      isAdmin,
      isPlatformAdmin,
      can,
      login,
      register,
      acceptInvite,
      logout,
      reload: load,
    }),
    [user, tenant, entitlements, permissions, loading, isAdmin, isPlatformAdmin, can, login, register, acceptInvite, logout, load],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used within AuthProvider");
  return ctx;
}
