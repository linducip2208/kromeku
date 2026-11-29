import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { useAuth } from "./context/AuthContext";
import { Layout } from "./components/Layout";
import { AcceptInvitePage, ForgotPasswordPage, LoginPage, RegisterPage, ResetPasswordPage, VerifyEmailPage } from "./pages/AuthPages";
import { PrivacyPage, TermsPage } from "./pages/LegalPages";
import { LandingPage } from "./pages/LandingPage";
import { OverviewPage } from "./pages/Overview";
import { ProductDetailPage } from "./pages/ProductDetail";
import { ProductsPage } from "./pages/Products";
import { ReviewQueuePage } from "./pages/Review";
import { WatchlistPage } from "./pages/Watchlist";
import { ConnectorsPage, SourcesPage } from "./pages/Sources";
import { HistoryPage, JobsPage } from "./pages/Jobs";
import { StoresPage } from "./pages/Stores";
import { InventoryPage } from "./pages/Inventory";
import { OrdersPage, PurchasesPage, SalesPage } from "./pages/Commerce";
import { ExportsPage, ImportsPage } from "./pages/Data";
import { AnalyticsPage, ProfitLossPage } from "./pages/Insights";
import { ApiKeysPage, IntegrationsPage } from "./pages/Workspace";
import { BillingPage } from "./pages/Billing";
import { SettingsPage, UsersPage } from "./pages/Governance";
import { ExtensionPage } from "./pages/Extension";
import { WooCommercePage } from "./pages/WooCommerce";
import { PlanningPage } from "./pages/Planning";
import { PlatformPage } from "./pages/Platform";
import { NotFoundPage, OnboardingPage } from "./pages/Onboarding";

function Protected() {
  const { user, loading } = useAuth();
  const location = useLocation();
  if (loading) {
    return (
      <div className="empty" style={{ minHeight: "100vh", justifyContent: "center" }}>
        <span className="spinner" style={{ color: "var(--primary)", width: 22, height: 22 }} />
        <p className="muted small" style={{ marginTop: 12 }}>Loading workspace…</p>
      </div>
    );
  }
  if (!user) return <Navigate to="/login" replace state={{ from: location.pathname }} />;
  return <Layout />;
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/register" element={<RegisterPage />} />
      <Route path="/accept-invite" element={<AcceptInvitePage />} />
      <Route path="/forgot-password" element={<ForgotPasswordPage />} />
      <Route path="/reset-password" element={<ResetPasswordPage />} />
      <Route path="/verify-email" element={<VerifyEmailPage />} />
      <Route path="/terms" element={<TermsPage />} />
      <Route path="/privacy" element={<PrivacyPage />} />
      <Route path="/" element={<LandingPage />} />

      <Route element={<Protected />}>
        <Route path="/overview" element={<OverviewPage />} />
        <Route path="/products" element={<ProductsPage />} />
        <Route path="/products/:id" element={<ProductDetailPage />} />
        <Route path="/review" element={<ReviewQueuePage />} />
        <Route path="/watchlist" element={<WatchlistPage />} />
        <Route path="/sources" element={<SourcesPage />} />
        <Route path="/connectors" element={<ConnectorsPage />} />
        <Route path="/jobs" element={<JobsPage />} />
        <Route path="/history" element={<HistoryPage />} />
        <Route path="/stores" element={<StoresPage />} />
        <Route path="/woocommerce" element={<WooCommercePage />} />
        <Route path="/planning" element={<PlanningPage />} />
        <Route path="/orders" element={<OrdersPage />} />
        <Route path="/purchases" element={<PurchasesPage />} />
        <Route path="/sales" element={<SalesPage />} />
        <Route path="/inventory" element={<InventoryPage />} />
        <Route path="/imports" element={<ImportsPage />} />
        <Route path="/exports" element={<ExportsPage />} />
        <Route path="/analytics" element={<AnalyticsPage />} />
        <Route path="/pnl" element={<ProfitLossPage />} />
        <Route path="/integrations" element={<IntegrationsPage />} />
        <Route path="/api-keys" element={<ApiKeysPage />} />
        <Route path="/billing" element={<BillingPage />} />
        <Route path="/users" element={<UsersPage />} />
        <Route path="/settings" element={<SettingsPage />} />
        <Route path="/extension" element={<ExtensionPage />} />
        <Route path="/platform" element={<PlatformPage />} />
        <Route path="/onboarding" element={<OnboardingPage />} />
        <Route path="*" element={<NotFoundPage />} />
      </Route>
    </Routes>
  );
}
