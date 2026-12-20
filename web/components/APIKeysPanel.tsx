"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "@/lib/api";
import { formatTime } from "@/lib/format";
import type { APIKey, CreatedAPIKey } from "@/lib/types";

const EXPIRY_OPTIONS = [
  { label: "30 days", value: 30 },
  { label: "90 days", value: 90 },
  { label: "365 days", value: 365 },
] as const;

// APIKeysPanel issues and revokes account-scoped bearer tokens. The
// plaintext token is shown once, immediately after creation; only its hash
// is stored by the API.
export function APIKeysPanel({ initialKeys }: { initialKeys: APIKey[] }) {
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [expiresInDays, setExpiresInDays] = useState<number>(90);
  const [created, setCreated] = useState<CreatedAPIKey | null>(null);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const { data: keys = initialKeys } = useQuery({
    queryKey: ["api-keys"],
    queryFn: api.listAPIKeys,
    initialData: initialKeys,
  });

  const createMutation = useMutation({
    mutationFn: () => api.createAPIKey({ name: name.trim(), expiresInDays }),
    onSuccess: (key) => {
      setCreated(key);
      setCopied(false);
      setName("");
      setError(null);
      queryClient.invalidateQueries({ queryKey: ["api-keys"] });
    },
    onError: (err) =>
      setError(err instanceof ApiError ? err.message : "The key could not be created."),
  });

  const revokeMutation = useMutation({
    mutationFn: (id: string) => api.revokeAPIKey(id),
    onSuccess: (_result, id) => {
      if (created?.id === id) setCreated(null);
      queryClient.invalidateQueries({ queryKey: ["api-keys"] });
    },
    onError: (err) =>
      setError(err instanceof ApiError ? err.message : "The key could not be revoked."),
  });

  async function copyToken() {
    if (!created) return;
    try {
      await navigator.clipboard.writeText(created.token);
      setCopied(true);
    } catch {
      setError("Copy failed. Select the token and copy it manually.");
    }
  }

  return (
    <section>
      <header className="mb-10">
        <span className="inline-flex items-center rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
          Account
        </span>
        <h1 className="mt-4 text-[40px] font-semibold leading-[1.12] tracking-normal text-obsidian sm:text-[56px]">
          API keys
        </h1>
        <p className="mt-3 max-w-[640px] text-[15px] leading-[1.6] text-steel">
          Machine credentials for the CLI, backend services, and CI. Each key belongs to your
          account and can only read or control that account&apos;s executions.
        </p>
      </header>

      <div className="mb-8 rounded-[36px] border border-cloud bg-snow p-7">
        <h2 className="text-[20px] font-semibold text-obsidian">Generate a key</h2>
        <p className="mt-2 max-w-[620px] text-[14px] leading-[1.6] text-steel">
          Name the key after the system that will use it. The token is shown once; Relay stores
          only its hash and a display prefix.
        </p>

        <form
          className="mt-6 flex flex-col gap-3 sm:flex-row sm:items-end"
          onSubmit={(event) => {
            event.preventDefault();
            if (!name.trim()) {
              setError("Give the key a name so you can identify it later.");
              return;
            }
            createMutation.mutate();
          }}
        >
          <label className="flex-1">
            <span className="mb-2 block text-[13px] font-medium text-graphite">Name</span>
            <input
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="Production deploy"
              maxLength={64}
              className="w-full rounded-[14px] border border-cloud bg-snow px-4 py-3 text-[14px] text-obsidian outline-none transition-colors placeholder:text-fog focus:border-mist"
            />
          </label>
          <label className="sm:w-[170px]">
            <span className="mb-2 block text-[13px] font-medium text-graphite">Expires</span>
            <select
              value={expiresInDays}
              onChange={(event) => setExpiresInDays(Number(event.target.value))}
              className="w-full rounded-[14px] border border-cloud bg-snow px-4 py-3 text-[14px] text-obsidian outline-none transition-colors focus:border-mist"
            >
              {EXPIRY_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>
          <button
            type="submit"
            disabled={createMutation.isPending}
            className="btn-obsidian px-5 py-3 text-[14px] font-normal disabled:pointer-events-none disabled:opacity-50"
          >
            {createMutation.isPending ? "Generating…" : "Generate key"}
          </button>
        </form>

        {error && <p className="mt-3 text-[13px] text-ember">{error}</p>}

        {created && (
          <div className="mt-6 rounded-[24px] border border-cloud bg-[#fafafa] p-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h3 className="text-[15px] font-semibold text-obsidian">
                  Copy “{created.name}” now
                </h3>
                <p className="mt-1 text-[13px] leading-[1.6] text-steel">
                  This token is shown once. Store it in the secret manager of the system that
                  will call Relay.
                </p>
              </div>
              <span className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 font-mono text-[12px] text-graphite">
                {created.prefix}…
              </span>
            </div>
            <div className="mt-4 flex flex-col gap-3 sm:flex-row">
              <input
                readOnly
                value={created.token}
                aria-label="New API key"
                onFocus={(event) => event.currentTarget.select()}
                className="w-full rounded-[14px] border border-cloud bg-snow px-4 py-3 font-mono text-[13px] text-graphite outline-none"
              />
              <button
                type="button"
                onClick={copyToken}
                className="shrink-0 rounded-[14px] border border-cloud bg-snow px-4 py-3 text-[14px] font-medium text-graphite transition-colors hover:border-obsidian hover:text-obsidian"
              >
                {copied ? "Copied" : "Copy token"}
              </button>
            </div>
            <p className="mt-3 text-[12px] leading-[1.6] text-fog">
              Expires {formatTime(created.expiresAt)}. Requests using this key act as your
              account; they cannot see other accounts&apos; executions or manage API keys.
            </p>
          </div>
        )}
      </div>

      <div className="overflow-hidden rounded-[36px] border border-cloud bg-snow">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-cloud px-7 py-5">
          <h2 className="text-[20px] font-semibold text-obsidian">Active keys</h2>
          <span className="text-[13px] text-steel">
            {keys.length} key{keys.length === 1 ? "" : "s"}
          </span>
        </div>

        {keys.length === 0 ? (
          <p className="px-7 py-16 text-center text-[15px] text-steel">
            No API keys yet. Generate one to authenticate a machine client.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-[14px]">
              <thead className="border-b border-cloud bg-[#fafafa] text-left text-[12px] font-medium text-fog">
                <tr>
                  <th className="px-7 py-4 font-medium">Name</th>
                  <th className="px-5 py-4 font-medium">Prefix</th>
                  <th className="px-5 py-4 font-medium">Created</th>
                  <th className="px-5 py-4 font-medium">Expires</th>
                  <th className="px-5 py-4 font-medium">Last used</th>
                  <th className="px-7 py-4 text-right font-medium">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-cloud">
                {keys.map((key) => (
                  <tr key={key.id} className="align-middle">
                    <td className="px-7 py-4 font-medium text-obsidian">{key.name}</td>
                    <td className="whitespace-nowrap px-5 py-4 font-mono text-[12px] text-steel">
                      {key.prefix}…
                    </td>
                    <td className="whitespace-nowrap px-5 py-4 text-steel">
                      {formatTime(key.createdAt)}
                    </td>
                    <td className="whitespace-nowrap px-5 py-4 text-steel">
                      {formatTime(key.expiresAt)}
                    </td>
                    <td className="whitespace-nowrap px-5 py-4 text-steel">
                      {key.lastUsedAt ? formatTime(key.lastUsedAt) : "Never"}
                    </td>
                    <td className="px-7 py-4 text-right">
                      <button
                        type="button"
                        disabled={revokeMutation.isPending}
                        onClick={() => {
                          if (
                            window.confirm(
                              `Revoke “${key.name}”? Clients using it will stop working immediately.`,
                            )
                          ) {
                            setError(null);
                            revokeMutation.mutate(key.id);
                          }
                        }}
                        className="rounded-[14px] border border-cloud bg-snow px-3.5 py-2 text-[13px] font-medium text-ember transition-colors hover:border-ember hover:bg-ember hover:text-snow disabled:pointer-events-none disabled:opacity-50"
                      >
                        Revoke
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <p className="mt-6 max-w-[720px] text-[13px] leading-[1.6] text-steel">
        Use a key as{" "}
        <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
          Authorization: Bearer relay_ak_…
        </code>
        . Expired and revoked keys are rejected with 401. The deployment-wide{" "}
        <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
          RELAY_API_TOKEN
        </code>{" "}
        remains an operator credential and is managed by the deployment owner, not here.
      </p>
    </section>
  );
}
