import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, api } from "./api";
import type { Meta } from "./types";

interface QueryState<T> {
  data: T | null;
  meta?: Meta;
  loading: boolean;
  error: ApiError | null;
  reload: () => void;
  setData: (value: T | null) => void;
}

/** Fetches a GET path; callers put all filters in the path string. */
export function useQuery<T>(path: string | null): QueryState<T> {
  const [data, setData] = useState<T | null>(null);
  const [meta, setMeta] = useState<Meta | undefined>(undefined);
  const [loading, setLoading] = useState<boolean>(!!path);
  const [error, setError] = useState<ApiError | null>(null);
  const [version, setVersion] = useState(0);
  const pathRef = useRef(path);

  useEffect(() => {
    pathRef.current = path;
    if (!path) {
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);
    api
      .get<T>(path)
      .then((res) => {
        if (cancelled) return;
        setData(res.data);
        setMeta(res.meta);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setError(err instanceof ApiError ? err : new ApiError(0, "unknown", "Request failed"));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [path, version]);

  const reload = useCallback(() => setVersion((v) => v + 1), []);

  return { data, meta, loading, error, reload, setData };
}

export function buildQuery(params: Record<string, string | number | boolean | undefined | null>): string {
  const search = new URLSearchParams();
  Object.entries(params).forEach(([key, value]) => {
    if (value === undefined || value === null || value === "") return;
    search.set(key, String(value));
  });
  const q = search.toString();
  return q ? `?${q}` : "";
}
