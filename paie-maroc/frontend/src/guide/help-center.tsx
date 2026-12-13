// « Centre d'aide » (Paramètres › Aide): searchable how-to articles bundled
// with the app (guide/articles/*.md), each linked to its page tour, plus the
// switch for first-visit tours.
import { useMemo, useState } from "react";
import { Markdown, parseArticle } from "./markdown";
import type { Article } from "./markdown";
import { useGuide } from "./guide-context";
import { TOURS, isGuidePage } from "./tours";
import { autoToursEnabled, setAutoToursEnabled } from "./guide-storage";

const raw = import.meta.glob("./articles/*.md", { query: "?raw", import: "default", eager: true }) as Record<string, string>;

export const ARTICLES: Article[] = Object.keys(raw)
  .sort()
  .map((path) => parseArticle(path.replace(/^.*\/|\.md$/g, ""), raw[path]));

export function normalizeSearch(value: string) {
  return value
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/[’']/g, " ")
    .toLowerCase();
}

/** Articles whose title, keywords or text contain every word of the query. */
export function searchArticles(articles: Article[], query: string): Article[] {
  const words = normalizeSearch(query).split(/\s+/).filter(Boolean);
  if (!words.length) return articles;
  return articles.filter((article) => {
    const haystack = normalizeSearch(`${article.title} ${article.keywords} ${article.body}`);
    return words.every((word) => haystack.includes(word));
  });
}

export function HelpCenter({ articles = ARTICLES }: { articles?: Article[] }) {
  const guide = useGuide();
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState(articles[0]?.id ?? "");
  const [autoTours, setAutoTours] = useState(autoToursEnabled);
  const results = useMemo(() => searchArticles(articles, query), [articles, query]);
  const article = results.find((item) => item.id === selected) ?? results[0];
  const tour = article && isGuidePage(article.tour) ? article.tour : null;

  return (
    <section className="panel help-center" aria-labelledby="help-center-title">
      <div className="panel-head">
        <div>
          <h2 id="help-center-title">Centre d’aide</h2>
          <p>Fiches pratiques pour chaque écran, et visites guidées.</p>
        </div>
        <label className="pm-check help-auto-tours">
          <input
            type="checkbox"
            checked={autoTours}
            onChange={(event) => {
              setAutoToursEnabled(event.target.checked);
              setAutoTours(event.target.checked);
            }}
          />
          Visite guidée à la première ouverture de chaque écran
        </label>
      </div>
      <div className="help-center-body">
        <div className="help-center-index">
          <label className="help-search">
            <span>Rechercher dans l’aide</span>
            <input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="ex. heures supplémentaires, SIMT, RIB" />
          </label>
          <p className="help-count" aria-live="polite">
            {results.length} fiche{results.length > 1 ? "s" : ""}
          </p>
          <ul className="help-list" aria-label="Fiches d’aide">
            {results.map((item) => (
              <li key={item.id}>
                <button
                  type="button"
                  className={item.id === article?.id ? "active" : ""}
                  aria-current={item.id === article?.id ? "true" : undefined}
                  onClick={() => setSelected(item.id)}
                >
                  {item.title}
                </button>
              </li>
            ))}
          </ul>
        </div>
        <article className="help-article" aria-label={article?.title ?? "Aucune fiche"}>
          {article ? (
            <>
              <Markdown source={article.body} />
              {tour && (
                <button type="button" className="button secondary" onClick={() => guide.startTour(tour)}>
                  Visite guidée : {TOURS[tour].title}
                </button>
              )}
            </>
          ) : (
            <p>Aucune fiche ne correspond à « {query} ».</p>
          )}
        </article>
      </div>
    </section>
  );
}
