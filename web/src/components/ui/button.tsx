import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Slot } from "radix-ui"

// Buttons are pills and icon buttons have 10px corners. An icon at either
// end of a pill sits 4px closer to the edge than text would: icons carry
// their own room, and the pill looks even. Default is ink,
// secondary is soft, ghost is muted text. There is no colored destructive
// button; destructive actions are outlined in ink and confirmed in a dialog.
const buttonVariants = cva(
  "group/button inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-full border-0 bg-clip-padding font-medium whitespace-nowrap transition-[background-color,opacity,color,transform] duration-(--duration-quick) ease-(--ease-out-soft) outline-none select-none active:not-disabled:scale-[.97] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:pointer-events-none disabled:opacity-40 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground hover:opacity-88",
        secondary: "bg-secondary text-secondary-foreground hover:bg-accent aria-expanded:bg-accent",
        ghost: "text-muted-foreground hover:bg-secondary hover:text-foreground aria-expanded:bg-secondary aria-expanded:text-foreground",
        outline: "text-foreground shadow-[inset_0_0_0_1px_var(--input)] hover:bg-secondary aria-expanded:bg-secondary",
        destructive: "text-foreground shadow-[inset_0_0_0_1px_var(--input)] hover:bg-secondary",
        link: "text-foreground underline-offset-4 hover:underline",
      },
      size: {
        default: "h-8 px-3.5 text-sm has-[>svg:first-child]:pl-2.5 has-[>svg:last-child]:pr-2.5",
        xs: "h-6 gap-1 px-2.5 text-xs has-[>svg:first-child]:pl-2 has-[>svg:last-child]:pr-2 [&_svg:not([class*='size-'])]:size-3",
        sm: "h-7 gap-1 px-3 text-sm has-[>svg:first-child]:pl-2.25 has-[>svg:last-child]:pr-2.25 [&_svg:not([class*='size-'])]:size-3.5",
        lg: "h-9 px-4 text-base has-[>svg:first-child]:pl-3 has-[>svg:last-child]:pr-3",
        icon: "size-8 rounded-[10px]",
        "icon-xs": "size-6 rounded-lg [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-7 rounded-[9px] [&_svg:not([class*='size-'])]:size-3.5",
        "icon-lg": "size-9 rounded-[11px]",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  }
)

function Button({
  className,
  variant = "default",
  size = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
  }) {
  const Comp = asChild ? Slot.Root : "button"

  return (
    <Comp
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
