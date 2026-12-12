declare namespace Cloudflare {
  interface GlobalProps {
    mainModule: typeof import("../src/worker/index");
  }
  interface Env {
    ASSETS: Fetcher;
    SEND_EMAIL: SendEmail;
    CONTACT_LIMITER: RateLimit;
    TURNSTILE_SITE_KEY?: string;
    TURNSTILE_SECRET_KEY?: string;
    CONTACT_TO?: string;
    CONTACT_FROM?: string;
  }
}
