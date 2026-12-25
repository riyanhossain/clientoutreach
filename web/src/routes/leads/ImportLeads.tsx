import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Upload } from "lucide-react";
import { api, ApiError } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { Label } from "../../components/ui/label";
import { count } from "../../lib/format";

interface ImportAnswer {
  created: number;
  merged: number;
  skipped: number;
  errors: { line: number; message: string }[];
  problem?: string;
}

/** ImportLeads uploads a CSV file of leads and says what was created, merged and skipped. */
export function ImportLeads({ base }: { base: string }) {
  const queryClient = useQueryClient();
  const upload = useMutation({
    // the file goes as the body itself, so the server reads it as one CSV
    mutationFn: (file: File) =>
      api<ImportAnswer>(`${base}/import`, {
        method: "POST",
        body: file,
        headers: { "Content-Type": "text/csv" },
      }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["leads"] }),
  });
  const res = upload.data;
  const fileError = upload.error instanceof ApiError ? upload.error.fields.file : undefined;

  return (
    <Panel title="Import a CSV file" icon={Upload}>
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          const file = new FormData(e.currentTarget).get("file");
          if (file instanceof File) upload.mutate(file);
        }}
      >
        <p className="text-small text-muted">
          The first row names the columns: name (required), website, email, country, city and segment. Each row needs an
          email or a website. Up to 5 MB.
        </p>
        <div className="grid gap-2">
          <Label htmlFor="file">File</Label>
          <input id="file" name="file" type="file" accept=".csv,text/csv" required className="text-small" />
          {fileError && <p className="text-small text-negative">{fileError}</p>}
        </div>
        <div className="flex justify-end">
          <Button type="submit" disabled={upload.isPending}>
            Import
          </Button>
        </div>
      </form>
      {res && (
        <div className="mt-4 grid gap-2 border-t pt-4" role="status">
          {res.problem ? (
            <p className="text-negative">
              <b className="font-medium">The file was not imported.</b> {res.problem}
            </p>
          ) : (
            <p className="tabular-nums">
              <b className="font-medium">
                {count(res.created)} created, {count(res.merged)} merged, {count(res.skipped)} skipped.
              </b>{" "}
              <span className="text-muted">Merged rows matched a lead you already had.</span>
            </p>
          )}
          {res.errors.length > 0 && (
            <table className="w-full text-left text-small">
              <caption className="text-left text-muted">
                Rows skipped, or imported without an address. Line 1 is the header.
              </caption>
              <tbody>
                {res.errors.map((e) => (
                  <tr key={e.line} className="border-b last:border-0">
                    <td className="w-20 py-1.5 tabular-nums">Line {e.line}</td>
                    <td className="py-1.5">{e.message}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}
    </Panel>
  );
}
