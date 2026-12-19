import { describe, expect, it } from "vitest";
import { listExecutionsPath } from "./api-shared";

describe("listExecutionsPath", () => {
  it("uses the bare endpoint when there are no parameters", () => {
    expect(listExecutionsPath()).toBe("/executions");
    expect(listExecutionsPath({})).toBe("/executions");
  });

  it("encodes status, limit and cursor for server-side pagination", () => {
    expect(listExecutionsPath({ status: "completed", limit: 25, cursor: "MjAyNi0x" })).toBe(
      "/executions?status=completed&limit=25&cursor=MjAyNi0x",
    );
  });

  it("omits empty values", () => {
    expect(listExecutionsPath({ status: undefined, limit: 0, cursor: "" })).toBe("/executions");
  });
});
