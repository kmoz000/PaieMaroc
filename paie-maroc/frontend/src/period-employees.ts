type PageLike<T> = { items?: T[] | null; nextCursor?: string | null };

/**
 * Walks every cursor page of a period roster. The backend caps one page at 200
 * rows, so payroll totals, controls and exports must never rely on a single page.
 */
export async function loadAllPages<T>(
  fetchPage: (cursor: string) => Promise<PageLike<T>>,
  maxPages = 1000,
): Promise<T[]> {
  const all: T[] = [];
  let cursor = "";
  for (let i = 0; i < maxPages; i++) {
    const page = await fetchPage(cursor);
    all.push(...(page.items ?? []));
    if (!page.nextCursor || page.nextCursor === cursor) break;
    cursor = page.nextCursor;
  }
  return all;
}
