"use client";

import { memo } from "react";
import { useReducedMotion } from "@multica/core/appearance";
import type { IssueChangedFileCount } from "@multica/core/issues/changed-files-schema";
import { NumberFlow } from "@multica/ui/components/ui/number-flow";
import { FileCode } from "@multica/ui/icons";
import { useLocale, useT } from "../../i18n";

export const IssueChangedFileBadge = memo(function IssueChangedFileBadge({
  count,
}: {
  count: IssueChangedFileCount;
}) {
  const { t } = useT("issues");
  const locale = useLocale();
  const reduceMotion = useReducedMotion();
  const prefix = count.incomplete ? "≥" : "";
  const label = `${t(($) => $.changed_files.title)} · ${prefix}${new Intl.NumberFormat(locale).format(count.count)}`;

  return (
    <span role="img" aria-label={label} title={label} className="inline-flex shrink-0 items-center gap-1 text-caption text-muted-foreground">
      <FileCode className="size-3.5" aria-hidden />
      <NumberFlow value={count.count} prefix={prefix} locales={locale} animated={!reduceMotion} aria-hidden />
    </span>
  );
});
