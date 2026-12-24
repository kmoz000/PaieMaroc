// « ? » button next to a complex field: opens a short explanation (hover,
// keyboard focus or click; Esc or a click outside closes and returns focus to
// the button). Rule-based figures use LegalTip (rules/legal-tip.tsx) instead.
import { InfoTip } from "../rules/info-tip";
import { t } from "../i18n";
import { HELP_TEXTS } from "./help-texts";
import type { HelpTopic } from "./help-texts";

export function HelpTip({ topic, label }: { topic: HelpTopic; label?: string }) {
  const title = t(HELP_TEXTS[topic].title);
  const body = HELP_TEXTS[topic].body.map((key) => t(key));
  return (
    <InfoTip className="help-tip" label={label ?? t("help.label", { title })} title={title} description={body.join(" ")}>
      {body.map((paragraph) => (
        <span className="info-tip-line help-tip-line" key={paragraph}>
          {paragraph}
        </span>
      ))}
    </InfoTip>
  );
}
