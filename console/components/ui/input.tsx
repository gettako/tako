import * as React from "react"
import { Input as InputPrimitive } from "@base-ui/react/input"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"

// The heights of the button sizes with the same names. Below 16px, iOS zooms in on a focused field.
const inputVariants = cva(
  "w-full min-w-0 border border-input bg-background py-1 text-base transition-colors outline-none file:inline-flex file:h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium file:text-foreground placeholder:text-muted-foreground focus-visible:border-ring disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive dark:bg-input/30",
  {
    variants: {
      size: {
        default: "h-9 rounded-lg px-2.5 md:text-sm",
        sm: "h-8 rounded-lg px-2.5 md:text-xs",
        lg: "h-11 rounded-xl px-4 md:text-[15px]",
      },
    },
    defaultVariants: { size: "default" },
  }
)

function Input({
  className,
  type,
  size,
  ...props
}: Omit<React.ComponentProps<"input">, "size"> &
  VariantProps<typeof inputVariants>) {
  return (
    <InputPrimitive
      type={type}
      data-slot="input"
      className={cn(inputVariants({ size }), className)}
      {...props}
    />
  )
}

export { Input }
