import * as React from "react";
import * as TooltipPrimitive from "@radix-ui/react-tooltip";
import { cn } from "@/lib/utils";

/**
 * Tooltip (Radix).
 *
 * Prefer this over native `title=`. Two reasons beyond styling:
 *  - native tooltips are Chrome OS chrome, not paint layer, so they never
 *    appear in the Playwright screenshots we use to review UI changes;
 *  - they cannot hold the multi-line explanations several columns need.
 *
 * Wrap the app once in `TooltipProvider`.
 */
export const TooltipProvider = TooltipPrimitive.Provider;
export const Tooltip = TooltipPrimitive.Root;
export const TooltipTrigger = TooltipPrimitive.Trigger;

export const TooltipContent = React.forwardRef<
  React.ElementRef<typeof TooltipPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof TooltipPrimitive.Content>
>(({ className, sideOffset = 6, ...props }, ref) => (
  <TooltipPrimitive.Portal>
    <TooltipPrimitive.Content
      ref={ref}
      sideOffset={sideOffset}
      className={cn(
        "z-50 max-w-xs rounded-lg border border-eve-border-light bg-surface-2 px-3 py-2",
        "font-ui text-xs leading-relaxed text-fg-secondary shadow-[0_8px_24px_rgba(0,0,0,0.5)]",
        "animate-in fade-in-0 zoom-in-95",
        "data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95",
        className,
      )}
      {...props}
    />
  </TooltipPrimitive.Portal>
));
TooltipContent.displayName = TooltipPrimitive.Content.displayName;
