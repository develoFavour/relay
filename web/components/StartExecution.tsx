"use client";

import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { api } from "@/lib/api";
import { buildPresets, type StartPreset } from "@/lib/start-presets";
import type { WorkflowInfo } from "@/lib/types";

function formatInput(preset: StartPreset): string {
  return JSON.stringify(preset.input, null, 2);
}

// StartExecution opens a right-hand drawer with curated recipes for the
// registered workflows. Starting navigates straight to the live execution
// view, where the reviewer can watch DAG updates and send the approval signal.
export function StartExecution({ workflows }: { workflows: WorkflowInfo[] }) {
  const router = useRouter();
  const presets = useMemo(() => buildPresets(workflows), [workflows]);
  const [open, setOpen] = useState(false);
  const [selectedId, setSelectedId] = useState<string>("");
  const [inputText, setInputText] = useState("{}");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  const selected = presets.find((preset) => preset.id === selectedId) ?? presets[0];

  function resetForOpen() {
    const first = presets[0];
    setSelectedId(first?.id ?? "");
    setInputText(first ? formatInput(first) : "{}");
    setError(null);
  }

  function choose(preset: StartPreset) {
    setSelectedId(preset.id);
    setInputText(formatInput(preset));
    setError(null);
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (!selected) return;
    let input: unknown;
    try {
      input = JSON.parse(inputText);
    } catch {
      setError("Input must be valid JSON.");
      return;
    }

    setPending(true);
    setError(null);
    try {
      const execution = await api.startExecution({
        workflow: selected.workflow,
        version: selected.version,
        input,
      });
      setOpen(false);
      router.push(`/executions/${execution.id}`);
      router.refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not start execution");
    } finally {
      setPending(false);
    }
  }

  if (presets.length === 0) return null;

  return (
    <>
      <button
        type="button"
        onClick={() => {
          resetForOpen();
          setOpen(true);
        }}
        className="btn-obsidian inline-flex items-center gap-2 px-4 py-2.5 text-[14px] font-normal"
      >
        <span aria-hidden="true">+</span>
        Start execution
      </button>

      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent
          side="right"
          className="w-full gap-0 overflow-hidden border-l border-cloud bg-snow p-0 sm:max-w-[480px]"
        >
          <SheetHeader className="border-b border-cloud px-7 py-6">
            <p className="text-[12px] font-medium uppercase tracking-wide text-ember">New run</p>
            <SheetTitle className="text-[26px] font-semibold leading-tight text-obsidian">
              Start execution
            </SheetTitle>
            <SheetDescription className="text-[14px] leading-[1.5] text-steel">
              Pick a recipe, review the JSON input, and launch it on this Relay instance.
            </SheetDescription>
          </SheetHeader>

          <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
            <div className="min-h-0 flex-1 space-y-6 overflow-y-auto px-7 py-6">
              <fieldset className="space-y-2.5">
                <legend className="mb-2 text-[13px] font-medium text-graphite">Preset</legend>
                {presets.map((preset) => {
                  const active = preset.id === selected?.id;
                  return (
                    <button
                      key={preset.id}
                      type="button"
                      onClick={() => choose(preset)}
                      aria-pressed={active}
                      className={`w-full rounded-[16px] border px-4 py-3.5 text-left transition-colors ${
                        active
                          ? "border-obsidian bg-[#fafafa]"
                          : "border-cloud bg-snow hover:border-mist"
                      }`}
                    >
                      <span className="flex flex-wrap items-center gap-2">
                        <span className="text-[14px] font-semibold text-obsidian">
                          {preset.label}
                        </span>
                        <span className="rounded-[12px] border border-cloud bg-snow px-2 py-0.5 text-[11px] text-steel">
                          {preset.workflow} v{preset.version}
                        </span>
                        {preset.badge && (
                          <span className="rounded-[12px] bg-ember px-2 py-0.5 text-[11px] font-medium leading-none text-snow">
                            {preset.badge}
                          </span>
                        )}
                      </span>
                      <span className="mt-1.5 block text-[13px] leading-[1.5] text-steel">
                        {preset.description}
                      </span>
                    </button>
                  );
                })}
              </fieldset>

              <div className="space-y-2">
                <label htmlFor="start-input" className="text-[13px] font-medium text-graphite">
                  Input JSON
                </label>
                <textarea
                  id="start-input"
                  value={inputText}
                  onChange={(event) => setInputText(event.target.value)}
                  rows={6}
                  spellCheck={false}
                  className="w-full rounded-[14px] border border-cloud bg-[#fafafa] px-4 py-3 font-mono text-[13px] text-graphite outline-none transition-colors focus:border-obsidian focus:bg-snow"
                />
              </div>

              {selected && (
                <p className="rounded-[14px] border border-cloud bg-[#fafafa] px-4 py-3 text-[13px] leading-[1.5] text-steel">
                  <span className="font-medium text-graphite">Next: </span>
                  {selected.followUp}
                </p>
              )}

              {error && (
                <p className="rounded-[14px] border border-ember/30 bg-ember/5 px-4 py-3 text-[13px] text-ember">
                  {error}
                </p>
              )}
            </div>

            <div className="flex items-center justify-end gap-3 border-t border-cloud px-7 py-5">
              <button
                type="button"
                onClick={() => setOpen(false)}
                className="rounded-[14px] border border-cloud bg-snow px-4 py-3 text-[14px] text-graphite transition-colors hover:border-mist"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={pending || !selected}
                className="btn-obsidian px-5 py-3 text-[14px] font-normal disabled:pointer-events-none disabled:opacity-50"
              >
                {pending ? "Starting…" : "Start execution"}
              </button>
            </div>
          </form>
        </SheetContent>
      </Sheet>
    </>
  );
}
