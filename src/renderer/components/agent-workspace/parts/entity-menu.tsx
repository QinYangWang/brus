"use client";

import * as React from "react"

import {
  CopyIcon,
  SquarePenIcon,
  InboxIcon,
  PinIcon,
} from "lucide-react"
import { ActionSwapBlurIcon } from "@/components/ui/action-swap-blur"
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuSeparator,
  MenuSub,
  MenuSubContent,
  MenuSubTrigger,
  MenuTrigger,
} from "@/components/ui/menu"

export type WorkspaceEntityMenuProps = {
  pinned: boolean
  trigger: React.ReactElement
  align?: "start" | "end"
  onRename: () => void
  onTogglePin: () => void
  onArchive?: () => void
  onReplaceWithNew: () => void
  onCopyTitle: () => void
  onCopyLink: () => void
  onCopySummary?: () => void
}

/** Context menu matching the top-bar `...` and sidebar thread action menus. */
export function WorkspaceEntityMenu({
  pinned,
  trigger,
  align = "end",
  onRename,
  onTogglePin,
  onArchive,
  onReplaceWithNew,
  onCopyTitle,
  onCopyLink,
  onCopySummary,
}: WorkspaceEntityMenuProps) {
  const skipFinalFocusRef = React.useRef(false)

  return (
    <Menu>
      <MenuTrigger render={trigger} />
      <MenuContent
        align={align}
        className="w-52"
        finalFocus={() => {
          if (skipFinalFocusRef.current) {
            skipFinalFocusRef.current = false
            return false
          }
          return true
        }}
      >
        <MenuItem
          onClick={() => {
            skipFinalFocusRef.current = true
            onRename()
          }}
        >
          <SquarePenIcon />
          <span>Rename</span>
        </MenuItem>
        <MenuItem onClick={onTogglePin}>
          <ActionSwapBlurIcon value={pinned ? "pinned" : "unpinned"}>
            {pinned ? <PinIcon className="fill-current" /> : <PinIcon />}
          </ActionSwapBlurIcon>
          <span>{pinned ? "Unpin" : "Pin"}</span>
        </MenuItem>
        {onArchive && (
          <MenuItem onClick={onArchive}>
            <InboxIcon />
            <span>Archive</span>
          </MenuItem>
        )}

        <MenuSeparator />

        <MenuItem onClick={onReplaceWithNew}>
          <SquarePenIcon />
          <span>Replace with New</span>
        </MenuItem>

        <MenuSeparator />

        <MenuSub>
          <MenuSubTrigger>
            <CopyIcon />
            <span>Copy</span>
          </MenuSubTrigger>
          <MenuSubContent className="w-44">
            <MenuItem onClick={onCopyTitle}>
              <span>Copy title</span>
            </MenuItem>
            <MenuItem onClick={onCopyLink}>
              <span>Copy link</span>
            </MenuItem>
            {onCopySummary && (
              <MenuItem onClick={onCopySummary}>
                <span>Copy summary</span>
              </MenuItem>
            )}
          </MenuSubContent>
        </MenuSub>
      </MenuContent>
    </Menu>
  )
}
