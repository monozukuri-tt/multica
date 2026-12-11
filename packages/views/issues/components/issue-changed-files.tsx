"use client";

import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type {
  IssueChangedFile,
  IssueChangedFileSource,
  IssueChangedFileStatus,
} from "@multica/core/issues/changed-files-schema";
import { issueChangedFilePatchOptions, issueChangedFilesOptions } from "@multica/core/issues/queries";
import { Button } from "@multica/ui/components/ui/button";
import { IconButton } from "@multica/ui/components/common/icon-button";
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from "@multica/ui/components/ui/dialog";
import { FileCode } from "@multica/ui/icons";
import { cn } from "@multica/ui/lib/utils";
import { DiffDetailSurface } from "../../common/task-transcript/detail-surfaces";
import { parseUnifiedDiff } from "../../common/task-transcript/trace-event-presenter";
import { useT } from "../../i18n";

const fileKey = (file: IssueChangedFile) => JSON.stringify([file.repository_id, file.path]);
const sourceKey = (source: IssueChangedFileSource) => JSON.stringify([source.task_id, source.worktree_id]);

export function IssueChangedFilesButton({ wsId, issueId, identifier, compact = false }: {
  wsId: string;
  issueId: string;
  identifier: string;
  compact?: boolean;
}) {
  const { t } = useT("issues");
  const label = t(($) => $.changed_files.title);
  const [started, setStarted] = useState(false);
  const [selectedFile, setSelectedFile] = useState<string>();
  const [selectedSource, setSelectedSource] = useState<string>();
  const query = useQuery({ ...issueChangedFilesOptions(wsId, issueId), enabled: started && !!wsId && !!issueId });
  const files = query.data?.files ?? [];
  const file = files.find((item) => fileKey(item) === selectedFile) ?? files[0];
  const source = file?.sources.find((item) => sourceKey(item) === selectedSource) ?? file?.sources[0];

  return (
    <Dialog onOpenChange={(open) => { if (open) setStarted(true); }}>
      {compact ? (
        <DialogTrigger render={
          <IconButton label={label} tooltipSide="bottom" className="text-muted-foreground">
            <FileCode aria-hidden />
          </IconButton>
        } />
      ) : (
        <DialogTrigger render={<Button variant="ghost" size="sm" />}>
          <FileCode aria-hidden />
          {label}
          {files.length > 0 && <span className="text-muted-foreground tabular-nums">{files.length}</span>}
        </DialogTrigger>
      )}
      <DialogContent data-testid="issue-changed-files-dialog" className="flex h-[min(42rem,calc(100%-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-5xl">
        <header className="shrink-0 border-b border-border px-4 py-3 pr-12">
          <DialogTitle className="text-title-sm">{label}</DialogTitle>
          <DialogDescription className="text-muted-foreground">
            {t(($) => $.changed_files.scope, { issue: identifier })}
          </DialogDescription>
        </header>
        {query.isPending ? (
          <p className="p-4 text-muted-foreground" role="status">{t(($) => $.changed_files.loading)}</p>
        ) : query.isError && !query.data ? (
          <div className="flex items-center gap-2 p-4">
            <p role="alert">{t(($) => $.detail.load_failed)}</p>
            <Button variant="outline" size="xs" onClick={() => void query.refetch()}>{t(($) => $.detail.load_retry)}</Button>
          </div>
        ) : (
          <>
            {query.data?.incomplete && <p className="shrink-0 border-b border-border px-4 py-2 text-caption text-muted-foreground">{t(($) => $.changed_files.incomplete)}</p>}
            {file && source ? (
              <div className="flex min-h-0 flex-1 flex-col sm:flex-row">
                <div className="max-h-40 shrink-0 space-y-1 overflow-y-auto border-b border-border p-2 sm:max-h-none sm:w-64 sm:border-r sm:border-b-0">
                  {files.map((item) => {
                    const key = fileKey(item);
                    const status = item.sources[0]?.status;
                    const issues = [...new Set(item.sources.map((origin) => origin.issue_identifier))].join(", ");
                    return (
                      <Button
                        key={key}
                        variant="ghost"
                        aria-pressed={key === fileKey(file)}
                        className="h-auto w-full justify-start gap-2 px-2 py-2 text-left aria-pressed:bg-accent aria-pressed:hover:bg-accent"
                        onClick={() => { setSelectedFile(key); setSelectedSource(undefined); }}
                      >
                        <span className="min-w-0 flex-1">
                          <span className="block truncate font-mono text-caption" title={item.path}>{item.path}</span>
                          <span className="block truncate text-caption text-muted-foreground" title={issues}>{item.repository} · {issues}</span>
                        </span>
                        {status && item.sources.every((origin) => origin.status === status) && <FileStatus status={status} />}
                      </Button>
                    );
                  })}
                </div>
                <div className="flex min-h-0 min-w-0 flex-1 flex-col">
                  <div className="shrink-0 space-y-2 border-b border-border px-4 py-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <FileStatus status={source.status} />
                      <h3 className="min-w-0 break-all font-mono text-body font-medium">
                        {source.old_path && <>{source.old_path} <span aria-hidden>→</span>{" "}</>}{file.path}
                      </h3>
                    </div>
                    <label className="flex items-center gap-2 text-caption text-muted-foreground">
                      {t(($) => $.changed_files.source)}
                      <select
                        className="min-w-0 rounded-md border border-border bg-background px-2 py-1 text-foreground"
                        value={sourceKey(source)}
                        onChange={(event) => setSelectedSource(event.target.value)}
                      >
                        {file.sources.map((origin) => (
                          <option key={sourceKey(origin)} value={sourceKey(origin)}>
                            {origin.issue_identifier} · {origin.branch || origin.task_id.slice(-8)} · {formatCaptureTime(origin.captured_at)}
                          </option>
                        ))}
                      </select>
                    </label>
                    {!source.final && <p className="text-caption text-muted-foreground">{t(($) => $.changed_files.last_capture)}</p>}
                  </div>
                  <div className="min-h-0 flex-1 overflow-auto" key={JSON.stringify([fileKey(file), sourceKey(source)])}>
                    <FilePatch wsId={wsId} issueId={issueId} file={file} source={source} />
                  </div>
                </div>
              </div>
            ) : (
              <p className="p-4 text-muted-foreground">
                {query.data?.available ? t(($) => $.changed_files.empty) : t(($) => $.changed_files.unavailable)}
              </p>
            )}
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}

function formatCaptureTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(undefined, { dateStyle: "short", timeStyle: "medium" });
}

function FileStatus({ status }: { status: IssueChangedFileStatus }) {
  const { t } = useT("issues");
  const labels = {
    A: t(($) => $.changed_files.added),
    C: t(($) => $.changed_files.copied),
    D: t(($) => $.changed_files.deleted),
    M: t(($) => $.changed_files.modified),
    R: t(($) => $.changed_files.renamed),
    T: t(($) => $.changed_files.type_changed),
    U: t(($) => $.changed_files.unmerged),
    X: t(($) => $.changed_files.changed),
    B: t(($) => $.changed_files.changed),
  };
  return (
    <span className={cn("shrink-0 text-caption", status === "A" ? "text-success" : status === "D" ? "text-destructive" : "text-muted-foreground")}>
      {labels[status]}
    </span>
  );
}

function FilePatch({ wsId, issueId, file, source }: {
  wsId: string;
  issueId: string;
  file: IssueChangedFile;
  source: IssueChangedFileSource;
}) {
  const { t } = useT("issues");
  const query = useQuery({ ...issueChangedFilePatchOptions(wsId, issueId, source, file.path), enabled: !source.omitted });
  const patch = query.data?.patch;
  const lines = useMemo(() => patch ? parseUnifiedDiff(patch) : [], [patch]);
  if (source.omitted || query.data?.omitted) {
    return <p className="p-4 text-muted-foreground">{t(($) => $.changed_files.patch_unavailable)}</p>;
  }
  if (query.isPending) return <p className="p-4 text-muted-foreground" role="status">{t(($) => $.changed_files.loading)}</p>;
  if (query.isError) {
    return (
      <div className="flex items-center gap-2 p-4">
        <p role="alert">{t(($) => $.detail.load_failed)}</p>
        <Button variant="outline" size="xs" onClick={() => void query.refetch()}>{t(($) => $.detail.load_retry)}</Button>
      </div>
    );
  }
  return lines.length > 0
    ? <DiffDetailSurface lines={lines} path={file.path} lineNumbers />
    : <p className="p-4 text-muted-foreground">{t(($) => $.changed_files.patch_unavailable)}</p>;
}
