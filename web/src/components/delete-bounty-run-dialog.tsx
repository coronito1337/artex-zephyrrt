"use client";

import * as React from "react";

import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import type { DeleteTaskOptions } from "@/lib/types";

const emptyOptions = (): DeleteTaskOptions => ({
  delete_assets: false,
  delete_traffic: false,
  delete_files: false,
  delete_findings: false,
  delete_llm_records: false,
});

// DeleteBountyRunDialog removes one Bounty run through the program-scoped
// endpoint. Cleanup is opt-in: findings and their reports survive unless the
// operator explicitly deletes them.
export function DeleteBountyRunDialog({
  runLabel,
  onDelete,
  onDeleted,
}: {
  runLabel: string;
  onDelete: (options: DeleteTaskOptions) => Promise<{ cleanup_warning?: string }>;
  onDeleted: () => void;
}) {
  const [open, setOpen] = React.useState(false);
  const [deleting, setDeleting] = React.useState(false);
  const [options, setOptions] = React.useState<DeleteTaskOptions>(emptyOptions);
  const prefix = React.useId();
  const shownLabel = runLabel.length > 60 ? `${runLabel.slice(0, 60)}…` : runLabel;

  const setOption = (key: keyof DeleteTaskOptions, checked: boolean) =>
    setOptions((current) => ({ ...current, [key]: checked }));

  const handleOpenChange = (next: boolean) => {
    if (deleting) return;
    setOpen(next);
    if (next) setOptions(emptyOptions());
  };

  const remove = async () => {
    setDeleting(true);
    try {
      const result = await onDelete(options);
      if (result.cleanup_warning) {
        toast.warning(`Run deleted; some external cleanup did not finish: ${result.cleanup_warning}`);
      } else {
        toast.success("Run deleted");
      }
      setOpen(false);
      onDeleted();
    } catch (error) {
      toast.error((error as Error).message);
    } finally {
      setDeleting(false);
    }
  };

  return (
    <AlertDialog open={open} onOpenChange={handleOpenChange}>
      <AlertDialogTrigger asChild>
        <Button size="sm" variant="ghost" className="text-destructive">
          Delete
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete run "{shownLabel}"?</AlertDialogTitle>
          <AlertDialogDescription>
            The run's task, execution records and exploration graph are permanently deleted. Choose any related data to
            remove as well; anything left unticked is kept.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="flex flex-col gap-2 text-sm">
          <label htmlFor={`${prefix}-findings`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-findings`}
              checked={options.delete_findings}
              onCheckedChange={(checked) => setOption("delete_findings", checked === true)}
            />
            <span>Findings from this run (also deletes their bounty reports)</span>
          </label>
          <label htmlFor={`${prefix}-traffic`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-traffic`}
              checked={options.delete_traffic}
              onCheckedChange={(checked) => setOption("delete_traffic", checked === true)}
            />
            <span>Captured traffic</span>
          </label>
          <label htmlFor={`${prefix}-files`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-files`}
              checked={options.delete_files}
              onCheckedChange={(checked) => setOption("delete_files", checked === true)}
            />
            <span>Run workspace files</span>
          </label>
          <label htmlFor={`${prefix}-assets`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-assets`}
              checked={options.delete_assets}
              onCheckedChange={(checked) => setOption("delete_assets", checked === true)}
            />
            <span>Assets not used by any other task</span>
          </label>
          <label htmlFor={`${prefix}-records`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-records`}
              checked={options.delete_llm_records}
              onCheckedChange={(checked) => setOption("delete_llm_records", checked === true)}
            />
            <span>LLM request records</span>
          </label>
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={deleting}>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={deleting}
            onClick={(event) => {
              event.preventDefault();
              void remove();
            }}
          >
            {deleting ? "Deleting…" : "Delete run"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
