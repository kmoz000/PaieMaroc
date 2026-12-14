// « ? » button next to a complex field: opens a short explanation (hover,
// keyboard focus or click; Esc or a click outside closes and returns focus to
// the button). Rule-based figures use LegalTip (rules/legal-tip.tsx) instead.
import { InfoTip } from "../rules/info-tip";
import { HELP_TEXTS } from "./help-texts";
import type { HelpTopic } from "./help-texts";

export function HelpTip({ topic, label }: { topic: HelpTopic; label?: string }) {
  const help = HELP_TEXTS[topic];
  return (
    <InfoTip className="help-tip" label={label ?? `Aide : ${help.title}`} title={help.title} description={help.body.join(" ")}>
      {help.body.map((paragraph) => (
        <span className="info-tip-line help-tip-line" key={paragraph}>
          {paragraph}
        </span>
      ))}
    </InfoTip>
  );
}
