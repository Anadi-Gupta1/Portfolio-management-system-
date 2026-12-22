import * as SwitchPrimitive from "@radix-ui/react-switch";
import type { ComponentProps } from "react";

// Radix implementation of the shadcn/ui Switch, styled with workspace tokens.
export function Switch({ className = "", ...props }: ComponentProps<typeof SwitchPrimitive.Root>) {
  return <SwitchPrimitive.Root data-slot="switch" className={`switch-track ${className}`} {...props}>
    <SwitchPrimitive.Thumb className="switch-thumb" data-slot="switch-thumb" />
  </SwitchPrimitive.Root>;
}
