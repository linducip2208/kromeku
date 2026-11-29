import { useEffect, useRef, useState, type CSSProperties } from "react";
import { Link, NavLink, Outlet, useLocation, useNavigate } from "react-router-dom";
import { api } from "../lib/api";
import { fmtDate, timeAgo } from "../lib/format";
import type { NotificationItem } from "../lib/types";
import { useAuth } from "../context/AuthContext";
import { Badge, Button, Icon } from "./ui";
import { LogoMark } from "./Logo";

interface MenuItem {
  to: string;
  label: string;
  icon: string;
  hint: string;
}

interface MenuColumn {
  title: string;
  items: MenuItem[];
}

interface MenuGroup {
  key: string;
  label: string;
  icon: string;
  columns: MenuColumn[];
  feature: { to: string; title: string; text: string; cta: string; icon: string };
}


const MENU: MenuGroup[] = [
  {
    key: "sources",
    label: "Sources",
    icon: "sources",
    columns: [
      {
        title: "Product sources",
        items: [
          { to: "/sources", label: "Sources", icon: "sources", hint: "Marketplace and web stores" },
          { to: "/connectors", label: "Marketplace connectors", icon: "connectors", hint: "Supported platforms" },
          { to: "/sources?tab=extractors", label: "Website extractors", icon: "api", hint: "Custom selectors per domain" },
          { to: "/imports", label: "Import files", icon: "imports", hint: "CSV and JSON" },
        ],
      },
      {
        title: "Scraping",
        items: [
          { to: "/jobs", label: "Scraping jobs", icon: "jobs", hint: "Queue, retries and worker pool" },
          { to: "/history", label: "Import history", icon: "history", hint: "Past extraction runs" },
          { to: "/extension", label: "Browser extension", icon: "extension", hint: "Device tokens and install" },
        ],
      },
    ],
    feature: {
      to: "/sources",
      title: "Collect from public pages",
      text: "Register a marketplace or point the extension at a product page. No login, paywall or CAPTCHA bypass.",
      cta: "Open sources",
      icon: "sources",
    },
  },
  {
    key: "catalog",
    label: "Catalog",
    icon: "products",
    columns: [
      {
        title: "Catalog",
        items: [
          { to: "/products", label: "All products", icon: "products", hint: "Normalized catalog" },
          { to: "/review", label: "Review queue", icon: "alert", hint: "Fix before publish" },
          { to: "/watchlist", label: "Watchlist", icon: "history", hint: "Price and stock monitoring" },
          { to: "/exports", label: "Exports", icon: "exports", hint: "Downloadable data" },
        ],
      },
      {
        title: "Insights",
        items: [
          { to: "/analytics", label: "Analytics", icon: "analytics", hint: "Catalog and price trends" },
          { to: "/jobs", label: "Recent activity", icon: "refresh", hint: "Latest pipeline events" },
        ],
      },
    ],
    feature: {
      to: "/products",
      title: "Add or import a product",
      text: "Start from a URL, the browser extension, CSV or JSON. Deduplication runs on every insert.",
      cta: "Open catalog",
      icon: "plus",
    },
  },
  {
    key: "woocommerce",
    label: "WooCommerce",
    icon: "stores",
    columns: [
      {
        title: "Publishing",
        items: [
          { to: "/woocommerce?tab=publish", label: "Publish products", icon: "exports", hint: "One or many stores" },
          { to: "/woocommerce?tab=mappings", label: "Category mapping", icon: "connectors", hint: "Source to WooCommerce" },
          { to: "/woocommerce?tab=activity", label: "Synchronization", icon: "jobs", hint: "Results, retries and failures" },
        ],
      },
      {
        title: "Stores",
        items: [
          { to: "/woocommerce?tab=stores", label: "Connected stores", icon: "stores", hint: "REST API credentials" },
          { to: "/woocommerce?tab=stores", label: "Auto-sync rules", icon: "refresh", hint: "Price and stock updates" },
          { to: "/stores", label: "Store directory", icon: "platform", hint: "All sales channels" },
        ],
      },
    ],
    feature: {
      to: "/woocommerce",
      title: "Publish to WooCommerce",
      text: "Queue products to one or many stores. Every publish is verified against the WooCommerce REST API before it is marked successful.",
      cta: "Open WooCommerce",
      icon: "stores",
    },
  },
  {
    key: "automation",
    label: "Automation",
    icon: "jobs",
    columns: [
      {
        title: "Scheduling",
        items: [
          { to: "/jobs", label: "Scraping jobs", icon: "jobs", hint: "Queue, retries and worker pool" },
          { to: "/watchlist", label: "Price monitoring", icon: "history", hint: "Watchlist alerts" },
          { to: "/woocommerce?tab=stores", label: "Auto-sync", icon: "refresh", hint: "Mapped products only" },
        ],
      },
      {
        title: "Rules",
        items: [
          { to: "/woocommerce?tab=stores", label: "Sync rules", icon: "settings", hint: "Per-store behaviour" },
          { to: "/jobs", label: "Queue health", icon: "analytics", hint: "Retries and dead letters" },
        ],
      },
    ],
    feature: {
      to: "/watchlist",
      title: "Keep prices current",
      text: "Watch a product, choose an interval and Kromeku re-queues it on schedule. Alerts land in the inbox.",
      cta: "Open watchlist",
      icon: "history",
    },
  },
  {
    key: "planning",
    label: "Planning",
    icon: "exports",
    columns: [
      {
        title: "Launch calendar",
        items: [
          { to: "/planning", label: "Publish calendar", icon: "jobs", hint: "Schedule products per store" },
          { to: "/planning?tab=campaigns", label: "Campaigns", icon: "exports", hint: "Group products for a launch" },
        ],
      },
      {
        title: "Team",
        items: [
          { to: "/planning?tab=tasks", label: "Tasks", icon: "users", hint: "Assign and track work" },
          { to: "/watchlist", label: "Price monitoring", icon: "history", hint: "Watchlist alerts" },
        ],
      },
    ],
    feature: {
      to: "/planning",
      title: "Plan the next launch",
      text: "Group products into a campaign, schedule the publish time per store and assign the review work to your team.",
      cta: "Open planning",
      icon: "exports",
    },
  },
  {
    key: "management",
    label: "Management",
    icon: "settings",
    columns: [
      {
        title: "Account",
        items: [
          { to: "/billing", label: "Subscription", icon: "billing", hint: "Plan and renewal" },
          { to: "/billing", label: "Usage & credits", icon: "analytics", hint: "Metered limits" },
          { to: "/users", label: "Team members", icon: "users", hint: "Roles and invites" },
        ],
      },
      {
        title: "Access",
        items: [
          { to: "/api-keys", label: "API keys", icon: "api", hint: "Scoped credentials" },
          { to: "/settings", label: "Audit log", icon: "history", hint: "Workspace change history" },
          { to: "/settings", label: "Settings", icon: "settings", hint: "Organization profile" },
        ],
      },
    ],
    feature: {
      to: "/billing",
      title: "Know what you are using",
      text: "Credits, product limits and storage are metered per workspace and shown on every invoice.",
      cta: "Open billing",
      icon: "billing",
    },
  },
  {
    key: "admin",
    label: "Admin",
    icon: "platform",
    columns: [
      {
        title: "Platform",
        items: [
          { to: "/platform", label: "Tenants", icon: "users", hint: "Workspaces and plans" },
          { to: "/platform?tab=billing", label: "Payments", icon: "billing", hint: "Invoices and revenue" },
        ],
      },
      {
        title: "Operations",
        items: [
          { to: "/platform?tab=system", label: "System health", icon: "platform", hint: "Database and queue" },
          { to: "/platform", label: "Usage analytics", icon: "analytics", hint: "Platform-wide totals" },
        ],
      },
    ],
    feature: {
      to: "/platform",
      title: "Platform console",
      text: "Suspend a tenant, change a plan or inspect queue health. Visible to platform administrators only.",
      cta: "Open console",
      icon: "platform",
    },
  },
];

export function Layout() {
  const { user, tenant, entitlements, logout, isPlatformAdmin } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [mobileNav, setMobileNav] = useState(false);
  const [openMenu, setOpenMenu] = useState<string | null>(null);
  const [userMenu, setUserMenu] = useState(false);
  const [notifOpen, setNotifOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [notifications, setNotifications] = useState<NotificationItem[]>([]);
  const [verifyBusy, setVerifyBusy] = useState(false);
  const [verifyState, setVerifyState] = useState<{ message: string; link?: string } | null>(null);
  const [unread, setUnread] = useState(0);
  const [search, setSearch] = useState("");
  const navRef = useRef<HTMLElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const notifRef = useRef<HTMLDivElement>(null);
  const createRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const closeTimer = useRef<number | null>(null);

  const cancelMenuClose = () => {
    if (closeTimer.current !== null) {
      window.clearTimeout(closeTimer.current);
      closeTimer.current = null;
    }
  };

  const openGroup = (key: string) => {
    cancelMenuClose();
    setOpenMenu(key);
  };

  const scheduleMenuClose = () => {
    cancelMenuClose();
    closeTimer.current = window.setTimeout(() => {
      setOpenMenu(null);
      closeTimer.current = null;
    }, 260);
  };

  useEffect(() => () => cancelMenuClose(), []);

  useEffect(() => {
    setMobileNav(false);
    setOpenMenu(null);
    cancelMenuClose();
    setUserMenu(false);
    setNotifOpen(false);
    setCreateOpen(false);
  }, [location.pathname]);

  useEffect(() => {
    const handler = (event: MouseEvent) => {
      const target = event.target as Node;
      if (menuRef.current && !menuRef.current.contains(target)) setUserMenu(false);
      if (notifRef.current && !notifRef.current.contains(target)) setNotifOpen(false);
      if (createRef.current && !createRef.current.contains(target)) setCreateOpen(false);
    };
    document.addEventListener("mousedown", handler);
    return () => document.removeEventListener("mousedown", handler);
  }, []);

  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        cancelMenuClose();
        setOpenMenu(null);
        setMobileNav(false);
        setUserMenu(false);
        setNotifOpen(false);
        setCreateOpen(false);
      }
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        searchRef.current?.focus();
      }
    };
    document.addEventListener("keydown", handler);
    return () => document.removeEventListener("keydown", handler);
  }, []);

  const loadNotifications = () => {
    api
      .get<{ notifications: NotificationItem[]; unread_count: number }>("/notifications?per_page=6")
      .then((res) => {
        setNotifications(res.data.notifications ?? []);
        setUnread(res.data.unread_count ?? 0);
      })
      .catch(() => undefined);
  };

  useEffect(() => {
    loadNotifications();
    const timer = window.setInterval(loadNotifications, 60_000);
    return () => window.clearInterval(timer);
  }, []);

  const initials = (user?.name ?? "U")
    .split(" ")
    .map((p) => p[0])
    .slice(0, 2)
    .join("")
    .toUpperCase();

  const trialDaysLeft =
    entitlements?.status === "trialing" && entitlements.trial_ends_at
      ? Math.ceil((new Date(entitlements.trial_ends_at).getTime() - Date.now()) / 86_400_000)
      : null;

  const canCreate = !!user && user.role !== "viewer";
  const groupActive = (group: MenuGroup) =>
    group.columns.some((column) =>
      column.items.some((item) => {
        const path = item.to.split("?")[0];
        return location.pathname === path || location.pathname.startsWith(`${path}/`);
      }),
    );

  const closeMenus = () => {
    setOpenMenu(null);
    setMobileNav(false);
  };

  return (
    <div>
      <header className="app-topbar">
        <div className="app-container topbar-main">
          <button
            className="topbar-icon-btn nav-burger"
            type="button"
            aria-label="Toggle navigation"
            aria-expanded={mobileNav}
            onClick={() => {
              const next = !mobileNav;
              setMobileNav(next);
              if (next) setOpenMenu(null);
            }}
          >
            <Icon name={mobileNav ? "close" : "menu"} size={18} />
          </button>

          <Link to="/overview" className="topbar-brand" aria-label="Kromeku dashboard">
            <span className="brand-mark"><LogoMark size={38} /></span>
            <span className="brand-text">
              <span className="brand-name">Kromeku</span>
              <span className="brand-sub">{tenant?.name ?? "Workspace"}</span>
            </span>
          </Link>

          <span className="topbar-divider" aria-hidden="true" />

          <form
            className="topbar-search"
            role="search"
            onSubmit={(event) => {
              event.preventDefault();
              if (search.trim()) {
                navigate(`/products?q=${encodeURIComponent(search.trim())}`);
                setSearch("");
              }
            }}
          >
            <Icon name="search" size={15} />
            <input
              ref={searchRef}
              type="search"
              placeholder="Search products, SKU or URL"
              aria-label="Search products"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
            <kbd>Ctrl K</kbd>
          </form>

          <div className="topbar-actions">
            {canCreate && (
              <div ref={createRef} style={{ position: "relative" }}>
                <button
                  className="btn-quick"
                  type="button"
                  onClick={() => setCreateOpen((v) => !v)}
                  aria-expanded={createOpen}
                >
                  <Icon name="plus" size={14} /> <span>New</span>
                </button>
                {createOpen && (
                  <div className="dropdown" style={{ top: 44 }}>
                    <div className="dropdown-head">
                      <strong>Create</strong>
                      <p className="muted tiny">Start from a record or a URL</p>
                    </div>
                    {[
                      { to: "/products", icon: "products", label: "Product" },
                      { to: "/sources", icon: "sources", label: "Source" },
                      { to: "/imports", icon: "imports", label: "Import file" },
                    ].map((item) => (
                      <button
                        key={item.to}
                        className="dropdown-item"
                        onClick={() => {
                          setCreateOpen(false);
                          navigate(item.to);
                        }}
                      >
                        <Icon name={item.icon} size={15} /> {item.label}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}

            <div ref={notifRef} style={{ position: "relative" }}>
              <button
                className="topbar-icon-btn"
                type="button"
                aria-label="Notifications"
                onClick={() => {
                  setNotifOpen((v) => !v);
                  loadNotifications();
                }}
              >
                <Icon name="bell" size={17} />
                {unread > 0 && <span className="icon-dot" />}
              </button>
              {notifOpen && (
                <div className="dropdown" style={{ width: 320 }}>
                  <div className="dropdown-head row-between">
                    <strong>
                      Notifications {unread > 0 && <Badge tone="accent">{unread} new</Badge>}
                    </strong>
                    <button
                      className="btn btn-ghost btn-sm"
                      onClick={() => {
                        void api.post("/notifications/read-all").then(() => loadNotifications());
                      }}
                    >
                      Mark all read
                    </button>
                  </div>
                  <div className="dropdown-scroll">
                    {notifications.length === 0 && (
                      <p className="muted small" style={{ padding: 12 }}>
                        You are all caught up.
                      </p>
                    )}
                    {notifications.map((n) => (
                      <div
                        key={n.id}
                        className={`notif-item ${n.read_at ? "" : "unread"}`}
                        onClick={() => {
                          void api.post(`/notifications/${n.id}/read`).then(() => loadNotifications());
                        }}
                      >
                        <strong>{n.title}</strong>
                        {n.body && <p>{n.body}</p>}
                        <p className="tiny">{timeAgo(n.created_at)}</p>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>

            <div ref={menuRef} style={{ position: "relative" }}>
              <button
                className="profile-trigger"
                type="button"
                onClick={() => setUserMenu((v) => !v)}
                aria-expanded={userMenu}
              >
                <span className="profile-avatar">{initials}</span>
                <span className="profile-name">
                  {user?.name}
                  <small>{entitlements?.plan_name ?? user?.role}</small>
                </span>
              </button>
              {userMenu && (
                <div className="dropdown">
                  <div className="dropdown-head">
                    <strong>{tenant?.name}</strong>
                    <p className="muted tiny">
                      {entitlements?.plan_name} · {entitlements?.status}
                    </p>
                  </div>
                  <button className="dropdown-item" onClick={() => navigate("/settings")}>
                    <Icon name="settings" size={15} /> Workspace settings
                  </button>
                  <button className="dropdown-item" onClick={() => navigate("/users")}>
                    <Icon name="users" size={15} /> Team members
                  </button>
                  <button className="dropdown-item" onClick={() => navigate("/billing")}>
                    <Icon name="billing" size={15} /> Billing &amp; usage
                  </button>
                  <div className="divider" />
                  <button
                    className="dropdown-item"
                    onClick={() => {
                      void logout().then(() => navigate("/login"));
                    }}
                  >
                    <Icon name="logout" size={15} /> Sign out
                  </button>
                </div>
              )}
            </div>
          </div>
        </div>

        <nav className={`topbar-nav ${mobileNav ? "open" : ""}`} ref={navRef} aria-label="Main navigation">
          <div className="app-container">
            <ul className="nav-menu">
              <li className="nav-item">
                <NavLink
                  to="/overview"
                  className={({ isActive }) => `nav-link ${isActive ? "active" : ""}`}
                  onClick={closeMenus}
                >
                  <Icon name="overview" size={15} />
                  <span>Dashboard</span>
                </NavLink>
              </li>

              {MENU.filter((group) => group.key !== "admin" || isPlatformAdmin).map((group) => {
                const expanded = openMenu === group.key;
                return (
                  <li
                    className="nav-item"
                    key={group.key}
                    onMouseEnter={() => {
                      if (window.matchMedia("(min-width: 1200px)").matches) openGroup(group.key);
                    }}
                    onMouseLeave={() => {
                      if (window.matchMedia("(min-width: 1200px)").matches) scheduleMenuClose();
                    }}
                  >
                    <button
                      type="button"
                      className={`nav-link dropdown-toggle ${expanded ? "show" : ""} ${
                        groupActive(group) ? "active" : ""
                      }`}
                      aria-haspopup="true"
                      aria-expanded={expanded}
                      onClick={() => {
                        cancelMenuClose();
                        setOpenMenu(expanded ? null : group.key);
                      }}
                    >
                      <Icon name={group.icon} size={15} />
                      <span>{group.label}</span>
                    </button>
                    <div
                      className={`dropdown-menu mega-menu has-feature ${expanded ? "show" : ""}`}
                      onMouseEnter={cancelMenuClose}
                    >
                      <div
                        className="mega-grid"
                        style={{ "--mega-cols": group.columns.length } as CSSProperties}
                      >
                        {group.columns.map((column) => (
                          <div className="mega-col" key={column.title}>
                            <div className="mega-title">{column.title}</div>
                            {column.items.map((item) => (
                              <Link className="mega-link" key={`${item.to}-${item.label}`} to={item.to} onClick={closeMenus}>
                                <span className="mega-icon">
                                  <Icon name={item.icon} size={15} />
                                </span>
                                <span className="mega-text">
                                  <strong>{item.label}</strong>
                                  <span>{item.hint}</span>
                                </span>
                              </Link>
                            ))}
                          </div>
                        ))}
                        <Link className="mega-feature" to={group.feature.to} onClick={closeMenus}>
                          <span className="mega-feature-icon">
                            <Icon name={group.feature.icon} size={16} />
                          </span>
                          <span className="mega-feature-title">{group.feature.title}</span>
                          <span className="mega-feature-text">{group.feature.text}</span>
                          <span className="mega-feature-cta">{group.feature.cta} →</span>
                        </Link>
                      </div>
                    </div>
                  </li>
                );
              })}
            </ul>
          </div>
        </nav>
      </header>

      <main className="app-main">
        <div className="app-container">
          {tenant && tenant.onboarding_step !== "completed" && location.pathname !== "/onboarding" && (
            <div className="banner">
              <Icon name="check" size={17} />
              <span>
                Finish workspace setup to unlock the full workflow — connect a source, install the extension and import your
                first products.
              </span>
              <div className="banner-action">
                <Button size="sm" variant="primary" onClick={() => navigate("/onboarding")}>
                  Continue setup
                </Button>
              </div>
            </div>
          )}
          {user && user.email_verified === false && (
            <div className="banner warning">
              <Icon name="alert" size={17} />
              <span>
                {verifyState?.message ??
                  `Confirm ${user.email} so we can send password resets and billing notices.`}
                {verifyState?.link && (
                  <>
                    {" "}
                    <a href={verifyState.link} target="_blank" rel="noreferrer">
                      Open verification link
                    </a>
                  </>
                )}
              </span>
              <div className="banner-action">
                <Button
                  size="sm"
                  loading={verifyBusy}
                  onClick={async () => {
                    setVerifyBusy(true);
                    try {
                      const res = await api.resendVerification();
                      setVerifyState({
                        message: res.data.email_sent
                          ? "Verification email sent. Check your inbox."
                          : "Email delivery is not configured on this instance. Use the link or ask your administrator.",
                        link: res.data.verify_url,
                      });
                    } catch {
                      setVerifyState({ message: "Could not send the verification email. Try again later." });
                    } finally {
                      setVerifyBusy(false);
                    }
                  }}
                >
                  Resend verification
                </Button>
              </div>
            </div>
          )}
          {entitlements?.status === "expired" && (
            <div className="banner danger">
              <Icon name="alert" size={17} />
              <span>Your subscription expired. Write operations are paused until you renew or switch to the Free plan.</span>
              <div className="banner-action">
                <Button size="sm" variant="primary" onClick={() => navigate("/billing")}>
                  Resolve billing
                </Button>
              </div>
            </div>
          )}
          {entitlements?.status === "past_due" && (
            <div className="banner warning">
              <Icon name="alert" size={17} />
              <span>
                Renewal payment is outstanding. Grace period ends {fmtDate(entitlements.grace_ends_at)}.
              </span>
              <div className="banner-action">
                <Button size="sm" onClick={() => navigate("/billing")}>
                  View invoice
                </Button>
              </div>
            </div>
          )}
          {trialDaysLeft !== null && trialDaysLeft <= 3 && trialDaysLeft >= 0 && (
            <div className="banner warning">
              <Icon name="alert" size={17} />
              <span>
                {trialDaysLeft === 0 ? "Your trial ends today." : `Your trial ends in ${trialDaysLeft} day${trialDaysLeft === 1 ? "" : "s"}.`}{" "}
                Keep your paid limits by choosing a plan.
              </span>
              <div className="banner-action">
                <Button size="sm" onClick={() => navigate("/billing")}>
                  Choose a plan
                </Button>
              </div>
            </div>
          )}
          <Outlet />
        </div>
      </main>
    </div>
  );
}
