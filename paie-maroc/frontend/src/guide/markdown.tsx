// Tiny markdown renderer for the bundled help articles. It builds React
// elements (text is escaped by React): headings, paragraphs, bullet and
// numbered lists, **bold** and `code`. No HTML is ever injected.
import type { ReactNode } from "react";

export type Article = {
  id: string;
  title: string;
  tour: string;
  keywords: string;
  body: string;
};

/** Splits the `---` front matter (key: value lines) from the body. */
export function parseArticle(id: string, raw: string): Article {
  const text = raw.replace(/\r\n/g, "\n");
  const meta: Record<string, string> = {};
  let body = text;
  const match = /^---\n([\s\S]*?)\n---\n?/.exec(text);
  if (match) {
    for (const line of match[1].split("\n")) {
      const at = line.indexOf(":");
      if (at > 0) meta[line.slice(0, at).trim()] = line.slice(at + 1).trim();
    }
    body = text.slice(match[0].length);
  }
  return { id, title: meta.title || id, tour: meta.tour || "", keywords: meta.keywords || "", body: body.trim() };
}

function inline(text: string, key: string): ReactNode[] {
  const parts: ReactNode[] = [];
  const pattern = /(\*\*[^*]+\*\*|`[^`]+`)/g;
  let last = 0;
  let index = 0;
  for (let found = pattern.exec(text); found; found = pattern.exec(text)) {
    if (found.index > last) parts.push(text.slice(last, found.index));
    const token = found[0];
    parts.push(
      token.startsWith("**") ? (
        <strong key={`${key}-${index++}`}>{token.slice(2, -2)}</strong>
      ) : (
        <code key={`${key}-${index++}`}>{token.slice(1, -1)}</code>
      ),
    );
    last = found.index + token.length;
  }
  if (last < text.length) parts.push(text.slice(last));
  return parts;
}

export function Markdown({ source }: { source: string }) {
  const blocks: ReactNode[] = [];
  const lines = source.replace(/\r\n/g, "\n").split("\n");
  let paragraph = [] as string[];
  let list = null as { ordered: boolean; items: string[] } | null;
  const flush = () => {
    const key = `b${blocks.length}`;
    if (paragraph.length) {
      blocks.push(<p key={key}>{inline(paragraph.join(" "), key)}</p>);
      paragraph = [];
    }
    if (list) {
      const items = list.items.map((item, i) => <li key={i}>{inline(item, `${key}-${i}`)}</li>);
      blocks.push(list.ordered ? <ol key={`${key}l`}>{items}</ol> : <ul key={`${key}l`}>{items}</ul>);
      list = null;
    }
  };
  for (const rawLine of lines) {
    const line = rawLine.trim();
    const heading = /^(#{1,3})\s+(.*)$/.exec(line);
    const bullet = /^[-*]\s+(.*)$/.exec(line);
    const numbered = /^\d+\.\s+(.*)$/.exec(line);
    if (!line) {
      flush();
    } else if (heading) {
      flush();
      const level = heading[1].length;
      const key = `h${blocks.length}`;
      // Article titles are shown by the help center; # becomes h3, ## h4…
      blocks.push(
        level === 1 ? (
          <h3 key={key}>{inline(heading[2], key)}</h3>
        ) : level === 2 ? (
          <h4 key={key}>{inline(heading[2], key)}</h4>
        ) : (
          <h5 key={key}>{inline(heading[2], key)}</h5>
        ),
      );
    } else if (bullet || numbered) {
      const ordered = Boolean(numbered);
      if (paragraph.length || (list && list.ordered !== ordered)) flush();
      if (!list) list = { ordered, items: [] };
      list.items.push((bullet ?? numbered)![1]);
    } else {
      if (list) flush();
      paragraph.push(line);
    }
  }
  flush();
  return <div className="markdown">{blocks}</div>;
}
