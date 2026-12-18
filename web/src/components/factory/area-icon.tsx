import type { ComponentType } from "react"
import {
  BookOpenIcon, BotIcon, BoxIcon, GitBranchIcon, GlobeIcon, HardDriveIcon, KeyRoundIcon, LayoutGridIcon, PaletteIcon,
  PlugIcon, ServerCogIcon, ServerIcon, ShieldIcon, SlidersHorizontalIcon, SquareTerminalIcon, UserRoundIcon, UsersIcon,
} from "lucide-react"

import type { AreaId } from "@/lib/nav"

type Icon = ComponentType<{ className?: string }>

// areaIcons are the areas' marks, the same in the navigation and in the
// breadcrumb, so the one leads the eye to the other.
export const areaIcons: Record<AreaId, Icon> = {
  overview: LayoutGridIcon,
  runs: SquareTerminalIcon,
  settings: SlidersHorizontalIcon,
}

// settingsIcons mark the pages of Settings, by address.
export const settingsIcons: Record<string, Icon> = {
  "/settings/account": UserRoundIcon,
  "/settings/appearance": PaletteIcon,
  "/settings/profiles": BotIcon,
  "/settings/library": BookOpenIcon,
  "/settings/credentials": KeyRoundIcon,
  "/settings/git": GitBranchIcon,
  "/settings/integrations": PlugIcon,
  "/settings/hosts": ServerIcon,
  "/settings/sandboxes": HardDriveIcon,
  "/settings/image": BoxIcon,
  "/settings/network": GlobeIcon,
  "/settings/people": UsersIcon,
  "/settings/domains": ShieldIcon,
  "/settings/server": ServerCogIcon,
}
