"use client";

import { useState } from "react";
import { generateApiToken } from "@/lib/token";

// ApiTokenGenerator creates deployment secrets in the browser only. The token
// is never sent to Relay; the operator pastes it into the host environment.
export function ApiTokenGenerator() {
  const [token, setToken] = useState("");
  const [copied, setCopied] = useState(false);
  const [copyError, setCopyError] = useState(false);

  function generate() {
    setToken(generateApiToken());
    setCopied(false);
    setCopyError(false);
  }

  async function copy() {
    if (!token) return;
    try {
      await navigator.clipboard.writeText(token);
      setCopied(true);
      setCopyError(false);
    } catch {
      setCopyError(true);
    }
  }

  return (
    <div className="rounded-[16px] border border-cloud bg-snow p-4">
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={generate}
          className="btn-obsidian px-4 py-2 text-[13px] font-medium"
        >
          {token ? "Generate another" : "Generate token"}
        </button>
        <button
          type="button"
          onClick={copy}
          disabled={!token}
          className="rounded-[14px] border border-cloud bg-snow px-4 py-2 text-[13px] text-graphite transition-colors hover:border-mist disabled:cursor-not-allowed disabled:opacity-45"
        >
          {copied ? "Copied" : "Copy"}
        </button>
      </div>

      {token && (
        <input
          readOnly
          aria-label="Generated secret"
          value={token}
          onFocus={(event) => event.currentTarget.select()}
          className="mt-3 w-full rounded-[14px] border border-cloud bg-paper px-3 py-2 font-mono text-[12px] text-graphite outline-none focus:border-ash"
        />
      )}

      <p className="mt-3 text-[12px] leading-[1.6] text-fog" role="status">
        {copyError
          ? "Clipboard access was blocked. Select the value above and copy it manually."
          : copied
            ? "Copied. Paste it into RELAY_API_TOKEN or ADMIN_PASSWORD in the host environment settings."
            : "Generated locally with 256 bits of randomness using the browser's Web Crypto API. Nothing is sent to a server."}
      </p>
    </div>
  );
}
