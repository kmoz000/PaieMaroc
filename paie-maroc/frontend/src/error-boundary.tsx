import { Component } from "react";
import type { ErrorInfo, ReactNode } from "react";
import { reportError } from "./telemetry";
import { t } from "./i18n";

/**
 * Last-resort boundary around the application: a rendering error shows a
 * recovery screen instead of a blank window, and is written to the local
 * crash log (sent only if crash reports are on).
 */
export class ErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    reportError("react_render", error, "react", info.componentStack ?? "");
  }

  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div className="rx-auth" role="alert">
        <main className="rx-auth-main">
          <section className="rx-auth-card">
            <h2>{t("eb.unProblemeDaffichageEstSurvenu")}</h2>
            <p>{t("eb.vosDonneesNeSontPas")}</p>
            <p className="rx-note">{t("eb.leDetailTechniqueEstEnregistre")}</p>
            <button type="button" className="button primary" onClick={() => window.location.reload()}>
              {t("eb.recharger")}
            </button>
          </section>
        </main>
      </div>
    );
  }
}
