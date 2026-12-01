import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Slot } from "radix-ui"

// Count and severity pills. signal marks what needs the user; severity is
// told by weight: nit faint outline, concern outline in ink, blocker filled.
const badgeVariants = cva(
  "group/badge inline-flex h-5.5 w-fit shrink-0 items-center justify-center gap-1.5 overflow-hidden rounded-full px-2.5 text-xs has-[>svg:first-child]:pl-2 has-[>svg:last-child]:pr-2 leading-none font-semibold whitespace-nowrap tnum [&>svg]:pointer-events-none [&>svg]:size-3!",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground",
        signal: "h-4.5 px-1.75 text-[11px] bg-signal text-signal-foreground",
        secondary: "bg-muted font-medium text-muted-foreground",
        outline: "text-muted-foreground shadow-[inset_0_0_0_1px_var(--input)]",
        nit: "text-severity-nit shadow-[inset_0_0_0_1px_var(--border)]",
        concern: "text-severity-concern shadow-[inset_0_0_0_1px_var(--input)]",
        blocker: "bg-severity-blocker text-background",
        destructive: "text-foreground shadow-[inset_0_0_0_1px_var(--input)]",
        ghost: "text-muted-foreground",
        link: "text-foreground underline-offset-4 hover:underline",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  }
)

function Badge({
  className,
  variant = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"span"> &
  VariantProps<typeof badgeVariants> & { asChild?: boolean }) {
  const Comp = asChild ? Slot.Root : "span"

  return (
    <Comp
      data-slot="badge"
      data-variant={variant}
      className={cn(badgeVariants({ variant }), className)}
      {...props}
    />
  )
}

export { Badge, badgeVariants }
