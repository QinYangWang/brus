import { Button as ButtonPrimitive } from "@base-ui/react/button"
import { cva, type VariantProps } from "class-variance-authority"

import { cn } from "@/lib/utils"

// Native desktop density: 32px default, 13px label, flat fills,
// hover is a fill change only. No press scale: native controls do not shrink.
// An icon marked data-icon="inline-start" / "inline-end" takes 2px off that side's padding, so the
// label and glyph look centred (the glyph's side bearing already adds space).
// A key cap inside a button sits about 6px from its corner, so it follows the button's radius.
// Corners read --radius-control (8px by default), with compact sizes at 75% and 50%. `inverse` and `glass` are for calls to
// action on pictures and tinted sections; `xl` is the hero size.
const buttonVariants = cva(
  "group/button relative inline-flex shrink-0 cursor-pointer items-center justify-center rounded-control text-ui font-medium whitespace-nowrap transition-[box-shadow,background-color,color,opacity] duration-150 ease-out outline-none select-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-64 aria-invalid:ring-2 aria-invalid:ring-destructive/30 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4 [&_svg:not([class*='opacity-'])]:opacity-80 [&_[data-slot=kbd]]:rounded-control-kbd",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground shadow-primary hover:bg-primary-hover active:bg-primary-active",
        secondary:
          "bg-secondary text-secondary-foreground hover:bg-foreground/6 aria-expanded:bg-foreground/6",
        outline:
          "bg-card text-foreground shadow-raised hover:bg-secondary aria-expanded:bg-secondary dark:bg-fill-hover dark:hover:bg-fill-active",
        ghost: "text-foreground hover:bg-secondary aria-expanded:bg-secondary",
        destructive: "bg-destructive text-destructive-foreground hover:bg-destructive-hover",
        link: "rounded-control text-primary-text underline-offset-4 hover:underline",
        inverse: "bg-foreground text-background hover:bg-foreground/85",
        glass: "bg-card/70 text-foreground shadow-raised backdrop-blur-xl hover:bg-card aria-expanded:bg-card",
      },
      size: {
        default: "h-8 gap-1.5 px-3 has-data-[icon=inline-end]:pe-2.5 has-data-[icon=inline-start]:ps-2.5",
        xs: "h-6 gap-1 rounded-control-sm px-2 text-ui-xs has-data-[icon=inline-end]:pe-1.5 has-data-[icon=inline-start]:ps-1.5 [&_svg:not([class*='size-'])]:size-3.5",
        sm: "h-7 gap-1.5 rounded-control-md px-2.5 has-data-[icon=inline-end]:pe-2 has-data-[icon=inline-start]:ps-2 [&_svg:not([class*='size-'])]:size-3.5",
        lg: "h-9 gap-2 px-3.5 text-ui-lg has-data-[icon=inline-end]:pe-3 has-data-[icon=inline-start]:ps-3",
        xl: "h-11 gap-2 px-5 text-ui-lg has-data-[icon=inline-end]:pe-4.5 has-data-[icon=inline-start]:ps-4.5",
        icon: "size-8",
        "icon-xs": "size-6 rounded-control-sm [&_svg:not([class*='size-'])]:size-3.5",
        "icon-sm": "size-7 rounded-control-md",
        "icon-lg": "size-9",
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
  ...props
}: ButtonPrimitive.Props & VariantProps<typeof buttonVariants>) {
  return (
    <ButtonPrimitive
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
