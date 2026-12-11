import { Activity, CircleAlert, Hourglass } from "@multica/ui/icons";
import { cn } from "@multica/ui/lib/utils";

export const workStatusTone = {
  waiting: "text-muted-foreground",
  action: "text-action-required",
  running: "text-info",
};

const icons = { waiting: Hourglass, action: CircleAlert, running: Activity };

export function WorkStatusIcon({
  status,
  label,
  className,
}: {
  status: keyof typeof icons;
  label?: string;
  className?: string;
}) {
  const Icon = icons[status];
  return (
    <Icon
      aria-hidden={label ? undefined : true}
      aria-label={label}
      role={label ? "img" : undefined}
      className={cn("size-3.5 shrink-0", workStatusTone[status], className)}
    />
  );
}
