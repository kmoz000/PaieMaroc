// Fuzzy matching for the command palette: accents, case and separators are
// ignored; every word of the query must match a word of the candidate by
// prefix (best), substring, subsequence, or with one typo (4+ letters).

export function fold(value: string): string {
  return value
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/[œŒ]/g, "oe")
    .replace(/[æÆ]/g, "ae")
    .replace(/[’'`\-_.,/()«»:;]/g, " ")
    .toLowerCase()
    .replace(/\s+/g, " ")
    .trim();
}

function isSubsequence(needle: string, haystack: string): boolean {
  let at = 0;
  for (const char of haystack) {
    if (char === needle[at]) at++;
    if (at === needle.length) return true;
  }
  return false;
}

/** Damerau–Levenshtein distance capped at 2 (enough for « one typo »). */
function closeEnough(a: string, b: string): boolean {
  if (Math.abs(a.length - b.length) > 1) return false;
  const rows = a.length + 1;
  const cols = b.length + 1;
  const d: number[][] = Array.from({ length: rows }, (_, i) => Array.from({ length: cols }, (_, j) => (i === 0 ? j : j === 0 ? i : 0)));
  for (let i = 1; i < rows; i++) {
    for (let j = 1; j < cols; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1, d[i - 1][j - 1] + cost);
      if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) d[i][j] = Math.min(d[i][j], d[i - 2][j - 2] + 1);
    }
  }
  return d[a.length][b.length] <= 1;
}

/**
 * Score of a candidate for a query (higher is better), or null when a word
 * of the query matches nothing. `primary` is the label, `secondary` extra
 * searchable text (keywords, matricule, job…), weighted lower.
 */
export function matchScore(query: string, primary: string, secondary = ""): number | null {
  const tokens = fold(query).split(" ").filter(Boolean);
  if (!tokens.length) return 0;
  const label = fold(primary);
  const labelWords = label.split(" ");
  const extraWords = fold(secondary).split(" ").filter(Boolean);
  let score = 0;
  for (const token of tokens) {
    const scoreIn = (words: string[], text: string): number => {
      if (words.some((word) => word === token)) return 4;
      if (words.some((word) => word.startsWith(token))) return 3;
      if (text.includes(token)) return 2;
      if (token.length >= 2 && words.some((word) => isSubsequence(token, word))) return 1;
      if (token.length >= 4 && words.some((word) => closeEnough(token, word.slice(0, token.length)) || closeEnough(token, word))) return 1;
      return 0;
    };
    const inLabel = scoreIn(labelWords, label);
    const inExtra = scoreIn(extraWords, extraWords.join(" ")) * 0.6;
    const best = Math.max(inLabel, inExtra);
    if (best === 0) return null;
    score += best;
  }
  if (label.startsWith(tokens.join(" "))) score += 2;
  return score / tokens.length;
}
