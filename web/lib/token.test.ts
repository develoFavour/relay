import { describe, expect, it } from "vitest";
import { generateApiToken } from "./token";

describe("generateApiToken", () => {
  it("returns 32 random bytes as 64 lowercase hex characters", () => {
    expect(generateApiToken()).toMatch(/^[0-9a-f]{64}$/);
  });

  it("honors a custom byte length", () => {
    expect(generateApiToken(16)).toMatch(/^[0-9a-f]{32}$/);
  });

  it("produces a fresh value on each call", () => {
    expect(generateApiToken()).not.toBe(generateApiToken());
  });

  it("rejects non-positive or fractional lengths", () => {
    expect(() => generateApiToken(0)).toThrow(RangeError);
    expect(() => generateApiToken(-1)).toThrow(RangeError);
    expect(() => generateApiToken(1.5)).toThrow(RangeError);
  });
});
