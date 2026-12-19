// generateApiToken returns a hex-encoded random token from the Web Crypto
// CSPRNG. The default 32 bytes (256 bits) suits RELAY_API_TOKEN and passwords.
export function generateApiToken(byteLength = 32): string {
  if (!Number.isInteger(byteLength) || byteLength < 1) {
    throw new RangeError("byteLength must be a positive integer");
  }
  const bytes = new Uint8Array(byteLength);
  globalThis.crypto.getRandomValues(bytes);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}
