export type ExtractionErrorCode =
  | "challenge"
  | "rate_limited"
  | "requires_login"
  | "layout_changed"
  | "no_product_data"
  | "requires_browser"
  | "unknown";

/** Carries a stable code alongside a user-facing extraction error message. */
export class ExtractionError extends Error {
  readonly code: ExtractionErrorCode;

  constructor(code: ExtractionErrorCode, message: string) {
    super(message);
    this.name = "ExtractionError";
    this.code = code;
  }
}
