import type { ComponentType } from "react"
import {
  BookOpenIcon, BotIcon, BoxIcon, GitBranchIcon, GlobeIcon, KeyRoundIcon, LayoutGridIcon, ServerIcon,
  SlidersHorizontalIcon, SquareTerminalIcon, UsersIcon,
} from "lucide-react"

import type { AreaId } from "@/lib/nav"

// areaIcons are the areas' marks, the same in the navigation and in the
// breadcrumb, so the one leads the eye to the other.
export const areaIcons: Record<AreaId, ComponentType<{ className?: string }>> = {
  overview: LayoutGridIcon,
  runs: SquareTerminalIcon,
  repositories: GitBranchIcon,
  profiles: BotIcon,
  skills: BookOpenIcon,
  machines: ServerIcon,
  image: BoxIcon,
  network: GlobeIcon,
  credentials: KeyRoundIcon,
  members: UsersIcon,
  settings: SlidersHorizontalIcon,
}
