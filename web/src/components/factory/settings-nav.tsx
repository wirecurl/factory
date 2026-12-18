import type { ReactNode } from "react"
import { Link, useLocation } from "wouter"
import { ArrowLeftIcon, ChevronRightIcon, ExternalLinkIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { usePolled } from "@/hooks/use-run"
import { api } from "@/lib/api"
import { activeSetting, settingsNav } from "@/lib/settings-nav"
import { cn } from "@/lib/utils"

import { settingsIcons } from "./area-icon"
import { Avatar, IconButton } from "./bits"
import { Column, Group, Item } from "./second-nav"
import { VersionButton } from "./version"

// useSettingsCounts is how many objects some pages of Settings hold, for
// the plain figure beside their names. Machines are followed live anyway;
// the rest is asked once a minute. A count that is not known shows none.
function useSettingsCounts(admin: boolean): Partial<Record<string, number>> {
  const { snapshot } = useHosts()
  const { data: profiles } = usePolled(api.profiles, 60000)
  const { data: library } = usePolled(api.library, 60000)
  const { data: credentials } = usePolled(api.credentials, 60000)
  const { data: people } = usePolled(() => (admin ? api.users() : Promise.resolve(undefined)), 60000, [admin])
  return {
    "/settings/profiles": profiles?.profiles.length,
    "/settings/library": library?.skills.length,
    "/settings/credentials": credentials?.credentials.length,
    "/settings/hosts": snapshot?.hosts.filter((h) => !h.removed).length,
    "/settings/people": people?.users.length,
  }
}

// SettingsNav is the navigation of Settings in the sidebar's place: the way
// back to where one was, and the pages in their groups.
export function SettingsNav({ back }: { back: string }) {
  const { user } = useAuth()
  const [location] = useLocation()
  const admin = user?.role === "admin"
  const nav = settingsNav(admin)
  const active = activeSetting(location, nav)
  const counts = useSettingsCounts(admin)
  return (
    <Column
      label="Settings"
      title="Settings"
      lead={
        <IconButton label="Leave Settings" className="size-9 shrink-0 rounded-full" asChild>
          <Link href={back}><ArrowLeftIcon /></Link>
        </IconButton>
      }
    >
      {nav.map((g) => (
        <Group key={g.label} label={g.label}>
          {g.links.map((l) => {
            const Icon = settingsIcons[l.href]
            return (
              <Item
                key={l.href}
                href={l.href}
                on={active === l}
                mark={Icon && <Icon className="mt-0.75 size-4 shrink-0 text-muted-foreground" />}
                title={l.title}
                meta={counts[l.href]}
              />
            )
          })}
        </Group>
      ))}
      <Group label="Help">
        <Item href="/docs/" external title="Documentation" meta={<ExternalLinkIcon className="mt-0.75 size-3.5" />} />
      </Group>
    </Column>
  )
}

function IndexRow({ href, title, icon, count, external }: { href: string; title: string; icon?: ReactNode; count?: number; external?: boolean }) {
  const className = "flex min-h-12 items-center gap-3.5 px-4 py-2.5 transition-colors duration-(--duration-quick) active:bg-accent"
  const body = (
    <>
      {icon && <span aria-hidden className="flex shrink-0 text-muted-foreground [&_svg]:size-5">{icon}</span>}
      <span className="min-w-0 flex-1 truncate">{title}</span>
      {count !== undefined && <span className="text-dim text-sm tnum">{count}</span>}
      {external ? <ExternalLinkIcon aria-hidden className="size-4 shrink-0 text-dim" /> : <ChevronRightIcon aria-hidden className="size-4.5 shrink-0 text-dim" />}
    </>
  )
  if (external) return <a href={href} target="_blank" rel="noreferrer" className={className}>{body}</a>
  return <Link href={href} className={className}>{body}</Link>
}

function IndexGroup({ label, children }: { label?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-1.5">
      {label && <h2 className="label px-4">{label}</h2>}
      <div className="flex flex-col overflow-hidden rounded-box bg-card py-1">{children}</div>
    </section>
  )
}

// SettingsIndex is Settings on a phone, the last tab: who is signed in,
// every page, and which Factory this is.
export function SettingsIndex() {
  const { user, signOut } = useAuth()
  const { connected } = useHosts()
  const admin = user?.role === "admin"
  const counts = useSettingsCounts(admin)
  const owner = user?.name ?? ""
  return (
    <div className="flex flex-1 flex-col">
      <div className="mx-auto flex w-full max-w-xl flex-col gap-6 px-4 pt-1 pb-8">
        <h1 className="px-1 font-semibold text-[28px] leading-9 tracking-[-.01em]">Settings</h1>
        <Link href="/settings/account" className="flex items-center gap-3.5 rounded-box bg-card px-4 py-3.5 transition-colors duration-(--duration-quick) active:bg-accent">
          <Avatar name={owner} className="size-11 bg-secondary text-sm" />
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="truncate font-semibold text-[17px]">{owner}</span>
            <span className="truncate text-muted-foreground text-sm">{admin ? "Admin" : "Member"} · Passkeys and API keys</span>
          </span>
          <ChevronRightIcon aria-hidden className="size-4.5 shrink-0 text-dim" />
        </Link>
        {settingsNav(admin).map((g) => {
          // The account has its own card above.
          const links = g.links.filter((l) => l.href !== "/settings/account")
          return (
            <IndexGroup key={g.label} label={g.label}>
              {links.map((l) => {
                const Icon = settingsIcons[l.href]
                return <IndexRow key={l.href} href={l.href} title={l.title} icon={Icon && <Icon />} count={counts[l.href]} />
              })}
            </IndexGroup>
          )
        })}
        <IndexGroup label="Help">
          <IndexRow href="/docs/" external title="Documentation" />
        </IndexGroup>
        <div className="flex flex-col items-center gap-3 pt-2">
          <Button variant="secondary" size="lg" className="w-full" onClick={signOut}>Sign out</Button>
          <p className={cn("flex items-center gap-2 text-xs text-dim tnum", !connected && "font-semibold text-foreground")}>
            <span aria-hidden className={cn("size-1.5 rounded-full", connected ? "bg-dim" : "shadow-[inset_0_0_0_1px_currentColor]")} />
            {connected ? "Connected to" : "Not connected to"} {window.location.host}
            <span>·</span>
            <VersionButton />
          </p>
        </div>
      </div>
    </div>
  )
}
