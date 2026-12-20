import { describe, expect, it } from "vitest";
import { createApi, listExecutionsPath } from "./api-shared";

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

describe("API key endpoints", () => {
  it("lists, creates and revokes account keys through the shared surface", async () => {
    const calls: { path: string; init?: RequestInit }[] = [];
    const api = createApi(async <T>(path: string, init?: RequestInit): Promise<T> => {
      calls.push({ path, init });
      return undefined as T;
    });

    await api.listAPIKeys();
    await api.createAPIKey({ name: "CI deploy", expiresInDays: 30 });
    await api.revokeAPIKey("key-1");

    expect(calls.map((call) => call.path)).toEqual([
      "/auth/api-keys",
      "/auth/api-keys",
      "/auth/api-keys/key-1",
    ]);
    expect(calls[1].init?.method).toBe("POST");
    expect(calls[1].init?.body).toBe(JSON.stringify({ name: "CI deploy", expiresInDays: 30 }));
    expect(calls[2].init?.method).toBe("DELETE");
  });
});
