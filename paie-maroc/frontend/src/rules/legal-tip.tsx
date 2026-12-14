// « ? » next to a rule-based item: plain explanation, the value the engine
// applies (engine-values.generated.ts) and the legal source, flagged
// « à confirmer » when the source has not been checked.
import { useSyncExternalStore } from "react";
import { useLocale } from "../i18n";
import { InfoTip } from "./info-tip";
import { getLegalYear, legalContent, legalMessage, onLegalYearChange, type RuleId } from "./legal-catalog";

function fill(text: string, params: Record<string, string>) {
  return text.replace(/\{(\w+)\}/g, (match, name: string) => params[name] ?? match);
}

export function LegalTip({ rule, year }: { rule: RuleId; /** Payroll year; default: the selected period's. */ year?: number }) {
  const locale = useLocale();
  const activeYear = useSyncExternalStore(onLegalYearChange, getLegalYear, getLegalYear);
  const content = legalContent(rule, year ?? activeYear, locale);
  const toConfirm = content.status === "toConfirm";
  const statusText =
    content.status === "toConfirm" ? legalMessage("legal.ui.toConfirm", locale) : content.status === "app" ? legalMessage("legal.ui.appRule", locale) : "";
  const description = [
    content.text,
    content.referenceOnly ? legalMessage("legal.ui.referenceOnly", locale) : "",
    `${legalMessage("legal.ui.source", locale)} : ${content.source}${statusText ? ` (${statusText})` : ""}`,
  ]
    .filter(Boolean)
    .join(" ");
  return (
    <InfoTip
      className="legal-tip"
      label={fill(legalMessage("legal.ui.button", locale), { title: content.title })}
      title={content.title}
      description={description}
    >
      <span className="info-tip-line" data-rule={rule}>
        {content.text}
      </span>
      {content.referenceOnly && <span className="info-tip-line">{legalMessage("legal.ui.referenceOnly", locale)}</span>}
      <span className="info-tip-source">
        <span>{legalMessage("legal.ui.source", locale)} :</span>
        <span>{content.source}</span>
        {statusText && <em className={`info-tip-badge${toConfirm ? "" : " app"}`}>{statusText}</em>}
      </span>
      {content.footer && <span className="info-tip-footer">{content.footer}</span>}
    </InfoTip>
  );
}
