import { APIKeysPanel } from "@/components/APIKeysPanel";
import { api } from "@/lib/api-server";

// Account-scoped machine credentials. The session cookie is forwarded by
// the server transport, so the initial list renders without a client fetch.
export default async function APIKeysPage() {
  const keys = await api.listAPIKeys();
  return <APIKeysPanel initialKeys={keys} />;
}
