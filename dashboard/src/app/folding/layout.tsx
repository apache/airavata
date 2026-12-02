import { ComingSoonHeader } from "@/components/FoldingParts";

// Every structure prediction page carries the mock-up header until the extension ships.
export default function FoldingLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="stack">
      <ComingSoonHeader />
      {children}
    </div>
  );
}
