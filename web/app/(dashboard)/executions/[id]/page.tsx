import { notFound } from "next/navigation";
import { LiveExecution } from "@/components/LiveExecution";
import { api, ApiError } from "@/lib/api-server";

// The detail page renders on the server first, then hands off to the live
// island for streaming updates.
export default async function ExecutionPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;

  try {
    const [execution, events] = await Promise.all([api.getExecution(id), api.getEvents(id)]);
    return <LiveExecution executionId={id} initialExecution={execution} initialEvents={events} />;
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) {
      notFound();
    }
    throw err;
  }
}
