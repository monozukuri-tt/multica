import { z } from "zod";

const WorktreeStatusSchema = z.enum(["A", "C", "D", "M", "R", "T", "U", "X", "B"]).catch("X");

const SourceSchema = z.object({
  task_id: z.string().min(1),
  worktree_id: z.string().min(1),
  issue_identifier: z.string().min(1),
  branch: z.string().default(""),
  status: WorktreeStatusSchema,
  old_path: z.string().optional(),
  omitted: z.boolean().default(false),
  final: z.boolean().default(false),
  captured_at: z.string().min(1),
});

const ChangedFileSchema = z.object({
  path: z.string().min(1),
  repository_id: z.string().min(1),
  repository: z.string().min(1),
  sources: z.array(SourceSchema).nonempty(),
});

export const IssueChangedFilesSchema = z.object({
  available: z.boolean().default(false),
  incomplete: z.boolean().default(false),
  files: z.array(ChangedFileSchema),
});

const IssueChangedFileCountSchema = z.object({
  count: z.number().int().nonnegative(),
  incomplete: z.boolean().default(false),
});

export const IssueChangedFileCountsSchema = z.record(z.uuid(), IssueChangedFileCountSchema);

export const IssueChangedFilePatchSchema = z.object({
  path: z.string().min(1),
  patch: z.string().default(""),
  omitted: z.boolean().default(false),
});

export type IssueChangedFiles = z.infer<typeof IssueChangedFilesSchema>;
export type IssueChangedFileCount = z.infer<typeof IssueChangedFileCountSchema>;
export type IssueChangedFileCounts = z.infer<typeof IssueChangedFileCountsSchema>;
export type IssueChangedFile = z.infer<typeof ChangedFileSchema>;
export type IssueChangedFileSource = z.infer<typeof SourceSchema>;
export type IssueChangedFileStatus = z.infer<typeof WorktreeStatusSchema>;
export type IssueChangedFilePatch = z.infer<typeof IssueChangedFilePatchSchema>;

export const EMPTY_ISSUE_CHANGED_FILES: IssueChangedFiles = { available: false, incomplete: false, files: [] };
