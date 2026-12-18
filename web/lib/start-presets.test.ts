import { describe, expect, it } from "vitest";
import { buildPresets } from "./start-presets";

describe("buildPresets", () => {
  it("returns curated presets in demo order when the workflows are registered", () => {
    const presets = buildPresets([
      { name: "hello", version: 1 },
      { name: "travel-booking", version: 1 },
    ]);
    expect(presets.map((p) => p.label)).toEqual([
      "Travel booking — happy path",
      "Travel booking — fail confirmation",
      "Hello",
    ]);
    expect(presets[0].input).toEqual({ traveler: "reviewer", failConfirm: false });
    expect(presets[1].input).toEqual({ traveler: "reviewer", failConfirm: true });
    expect(presets[1].badge).toBe("Saga rollback");
  });

  it("adds generic presets for workflows without curated recipes and skips absent ones", () => {
    const presets = buildPresets([
      { name: "zeta", version: 2 },
      { name: "hello", version: 1 },
      { name: "zeta", version: 1 },
    ]);
    expect(presets.map((p) => `${p.workflow}@${p.version}`)).toEqual([
      "hello@1",
      "zeta@1",
      "zeta@2",
    ]);
    expect(presets[1].input).toEqual({});
  });
});
