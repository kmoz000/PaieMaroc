import { describe, expect, it } from "vitest";
import { removeUserState } from "./user-actions";

const admin = { id: 1, role: "admin", enabled: true, paused: false };
const admin2 = { id: 2, role: "admin", enabled: true, paused: false };
const manager = { id: 3, role: "manager", enabled: true, paused: false };

describe("« Supprimer » in the local users list", () => {
  it("is never shown to a non-administrator", () => {
    expect(removeUserState(manager, admin, [admin, manager])).toBe("hidden");
    expect(removeUserState(manager, manager, [admin, manager])).toBe("hidden");
  });
  it("is enabled for an administrator on another account", () => {
    expect(removeUserState(admin, manager, [admin, manager])).toBe("enabled");
    expect(removeUserState(admin, admin2, [admin, admin2, manager])).toBe("enabled");
  });
  it("is disabled on oneself, on accounts of the main site and on the last enabled administrator", () => {
    expect(removeUserState(admin, admin, [admin, manager])).toBe("disabled");
    expect(removeUserState(admin, { ...manager, managedByMain: true }, [admin, manager])).toBe("disabled");
    const pausedActor = { ...admin, paused: true };
    expect(removeUserState(pausedActor, admin2, [pausedActor, admin2])).toBe("disabled");
  });
});
