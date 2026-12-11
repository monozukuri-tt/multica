"use client";

import { AnimatePresence, motion } from "motion/react";
import { useReducedMotion } from "@multica/core/appearance";
import { MessageCircle } from "@multica/ui/icons";
import { useQuery } from "@tanstack/react-query";
import { UI_EASE_IN, UI_EASE_OUT, UI_MOTION_DURATION } from "@multica/ui/lib/motion";
import { useChatStore } from "@multica/core/chat";
import {
  chatSessionsOptions,
  countUnreadChatSessions,
  hasPendingChatTasksOptions,
  pendingChatTasksOptions,
} from "@multica/core/chat/queries";
import { useWorkspaceId } from "@multica/core/hooks";
import { createLogger } from "@multica/core/logger";
import { useShortcut } from "@multica/core/shortcuts";
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@multica/ui/components/ui/tooltip";
import { useIsMobile } from "@multica/ui/hooks/use-mobile";
import { ShortcutKeycaps } from "../../common/shortcut-keycaps";
import { WorkStatusIcon } from "../../common/work-status-icon";
import { useT } from "../../i18n";

const logger = createLogger("chat.ui");

/**
 * The floating launcher. From `md` up the bottom bar carries quick chat, so
 * this is the launcher for narrow windows only.
 */
export function ChatFab() {
  const { t } = useT("chat");
  const isMobile = useIsMobile();
  const wsId = useWorkspaceId();
  const isOpen = useChatStore((s) => s.isOpen);
  const toggle = useChatStore((s) => s.toggle);
  // The keyboard route to this button is only useful if it's discoverable, so
  // the tooltip carries the current binding (Settings → Shortcuts can rebind or
  // clear it, hence the null case).
  const shortcut = useShortcut("toggleChat");
  const { data: sessions = [] } = useQuery(chatSessionsOptions(wsId));
  const { data: hasPending } = useQuery({
    ...hasPendingChatTasksOptions(wsId),
    enabled: !isOpen && isMobile,
  });
  const { data: pendingStatus } = useQuery({
    ...pendingChatTasksOptions(wsId),
    enabled: !isOpen && isMobile && hasPending?.has_pending === true,
    select: ({ tasks }) => tasks.some((task) => task.status === "running")
      ? "running" as const
      : tasks.length > 0 ? "waiting" as const : null,
  });
  const workStatus = hasPending?.has_pending ? pendingStatus : null;

  const reduceMotion = useReducedMotion();
  const visible = !isOpen && isMobile;

  const unreadSessionCount = countUnreadChatSessions(sessions);
  const handleClick = () => {
    logger.info("fab.click (open chat)", { unreadSessionCount, workStatus });
    toggle();
  };

  const tooltip = workStatus === "running"
    ? t(($) => $.fab.running)
    : workStatus === "waiting"
      ? t(($) => $.status_pill.stages.queued)
      : unreadSessionCount > 0
        ? t(($) => $.fab.unread, { count: unreadSessionCount })
        : t(($) => $.fab.default);

  return (
    <AnimatePresence initial={false}>
      {visible && (
        <motion.div
          key="chat-fab"
          initial={reduceMotion ? false : { opacity: 0, scale: 0.85 }}
          animate={{
            opacity: 1,
            scale: 1,
            transition: { duration: reduceMotion ? 0 : UI_MOTION_DURATION.fast, ease: UI_EASE_OUT },
          }}
          exit={
            reduceMotion
              ? { opacity: 0, transition: { duration: 0 } }
              : {
                  opacity: 0,
                  scale: 0.85,
                  transition: { duration: UI_MOTION_DURATION.micro, ease: UI_EASE_IN },
                }
          }
          className="absolute bottom-[var(--chat-launcher-inset)] right-[var(--chat-launcher-inset)] z-50"
        >
          <Tooltip>
            <TooltipTrigger
              onClick={handleClick}
              aria-label={tooltip}
              className={
                // Geometry comes from the shared tokens so the clearance pages
                // reserve for this corner is derived from the same numbers.
                "relative flex size-[var(--chat-launcher-size)] touch-manipulation items-center justify-center rounded-full bg-surface-raised text-muted-foreground shadow-[var(--floating-shadow)] ring-1 ring-surface-border transition-[background-color,color,box-shadow] hover:bg-surface-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/70 focus-visible:ring-offset-2 focus-visible:ring-offset-page-canvas active:bg-surface-hover"
              }
            >
              <MessageCircle className="size-5" />
              {workStatus && (
                <span className="absolute -right-0.5 -top-0.5 flex size-4 items-center justify-center rounded-full bg-surface-raised ring-1 ring-surface-border">
                  <WorkStatusIcon status={workStatus} className="size-3" />
                </span>
              )}
            </TooltipTrigger>
            <TooltipContent side="top" sideOffset={10}>
              {tooltip}
              {shortcut ? <ShortcutKeycaps shortcut={shortcut} className="ml-1.5" /> : null}
            </TooltipContent>
          </Tooltip>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
