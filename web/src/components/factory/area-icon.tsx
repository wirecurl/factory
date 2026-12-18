import type { ComponentType } from "react"
import {
  BellIcon, BookOpenIcon, EllipsisIcon, BotIcon, BoxIcon, FoldersIcon, GaugeIcon, GitBranchIcon, GlobeIcon, HardDriveIcon, HouseIcon, KeyRoundIcon, PaletteIcon,
  PlugIcon, Settings2Icon, ServerCogIcon, ServerIcon, ShieldIcon, SlidersHorizontalIcon, SquarePenIcon, SquareTerminalIcon, UserRoundIcon, UsersIcon,
} from "lucide-react"

import type { AreaId, Tab } from "@/lib/nav"

type Icon = ComponentType<{ className?: string }>

// areaIcons are the areas' marks, the same in the navigation and in the
// breadcrumb, so the one leads the eye to the other.
export const areaIcons: Record<AreaId, Icon> = {
  home: HouseIcon,
  projects: FoldersIcon,
  settings: SlidersHorizontalIcon,
}

// tabIcons mark the tabs of the phone layout.
export const tabIcons: Record<Tab, Icon> = {
  needs: BellIcon,
  projects: FoldersIcon,
  home: SquarePenIcon,
  settings: EllipsisIcon,
}

// RunIcon marks a run where it stands among other things, such as links.
export const RunIcon: Icon = SquareTerminalIcon

// settingsIcons mark the pages of Settings, by address.
export const settingsIcons: Record<string, Icon> = {
  "/settings/account": UserRoundIcon,
  "/settings/appearance": PaletteIcon,
  "/settings/defaults": Settings2Icon,
  "/settings/profiles": BotIcon,
  "/settings/library": BookOpenIcon,
  "/settings/credentials": KeyRoundIcon,
  "/settings/git": GitBranchIcon,
  "/settings/integrations": PlugIcon,
  "/settings/hosts": ServerIcon,
  "/settings/sandboxes": HardDriveIcon,
  "/settings/image": BoxIcon,
  "/settings/network": GlobeIcon,
  "/settings/operation": GaugeIcon,
  "/settings/people": UsersIcon,
  "/settings/domains": ShieldIcon,
  "/settings/server": ServerCogIcon,
}
