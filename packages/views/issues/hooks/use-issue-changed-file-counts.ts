"use client";

import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { issueChangedFileCountsOptions } from "@multica/core/issues/queries";
import { useIsGuest } from "@multica/core/permissions";
import type { Issue } from "@multica/core/types";

export function useIssueChangedFileCounts(
  wsId: string,
  issues: readonly Pick<Issue, "id">[],
  extraIssueIds?: ReadonlySet<string>,
) {
  const guest = useIsGuest(wsId);
  const issueIds = useMemo(() => {
    const ids = new Set(extraIssueIds);
    for (const issue of issues) ids.add(issue.id);
    return [...ids].sort();
  }, [issues, extraIssueIds]);
  const { data } = useQuery(issueChangedFileCountsOptions(wsId, issueIds, !guest));
  return guest ? undefined : data;
}
