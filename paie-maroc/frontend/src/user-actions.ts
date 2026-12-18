// Visibility of the « Supprimer » action of the local « Utilisateurs » list.
// The Go side (DeleteUser) re-checks every rule; this only shapes the UI.

export type RemovableUser = { id: number; role: string; enabled: boolean; paused?: boolean; managedByMain?: boolean };

/**
 * "hidden" for a non-administrator, "disabled" for oneself, an account of the
 * main instance or the last enabled administrator, "enabled" otherwise.
 */
export function removeUserState(current: RemovableUser, user: RemovableUser, users: RemovableUser[]): "hidden" | "disabled" | "enabled" {
  if (current.role !== "admin") return "hidden";
  if (user.id === current.id || user.managedByMain) return "disabled";
  if (user.role === "admin" && user.enabled) {
    const others = users.filter((other) => other.id !== user.id && other.role === "admin" && other.enabled && !other.paused);
    if (others.length === 0) return "disabled";
  }
  return "enabled";
}
