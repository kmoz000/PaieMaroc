export type EmployeeHit = { id: string; firstName: string; lastName: string; jobTitle?: string; siteId?: string };

export type EmployeeSearchPage = { items: EmployeeHit[]; nextCursor: string };

/** What the Workspace gives the palette (everything already filtered by the user's rights). */
export type PaletteHostProps = {
  username: string;
  /** Site selected in the header ("ALL" = every allowed site). */
  siteId: string;
  isAdmin: boolean;
  /** Navigation entries the user may open. */
  pages: { route: string; label: string }[];
  periods: { period: string; status: string }[];
  activePeriod: string;
  sites: { id: string; name: string }[];
  /** Backend search (paginated, site-scoped, rights-aware). */
  searchEmployees: (query: string, siteId: string, cursor: string) => Promise<EmployeeSearchPage>;
  openEmployee: (id: string) => void;
  newEmployee: () => void;
  newPeriod: () => void;
  selectPeriod: (period: string) => void;
  selectSite: (siteId: string) => void;
  goTo: (route: string) => void;
};
