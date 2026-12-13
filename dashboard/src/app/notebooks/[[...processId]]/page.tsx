import NotebooksClient from "@/components/NotebooksClient";

// Only the bare /notebooks/ page is emitted into the static export; requests for
// /notebooks/<processId> fall back to this export in internal/server/dashboard.go
// and read the process id from the URL in the browser.
export function generateStaticParams() {
  return [{ processId: [] }];
}

export default function NotebooksPage() {
  return <NotebooksClient />;
}
