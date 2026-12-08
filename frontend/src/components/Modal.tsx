import { useEffect, useRef, useId, useState } from "react";
import { createPortal } from "react-dom";
import { Maximize2, Minimize2, X } from "lucide-react";

interface ModalProps {
  open: boolean;
  onClose: () => void;
  title: string;
  children: React.ReactNode;
  width?: string;
  allowFullscreen?: boolean;
  defaultFullscreen?: boolean;
  closeOnBackdrop?: boolean;
  showClose?: boolean;
}

export function Modal({
  open,
  onClose,
  title,
  children,
  width = "max-w-4xl",
  allowFullscreen = false,
  defaultFullscreen = false,
  closeOnBackdrop = false,
  showClose = true,
}: ModalProps) {
  const overlayRef = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const [mounted, setMounted] = useState(false);
  const [fullscreen, setFullscreen] = useState(defaultFullscreen);

  useEffect(() => {
    setMounted(true);
  }, []);

  useEffect(() => {
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    if (open) {
      document.addEventListener("keydown", handleEsc);
      document.body.style.overflow = "hidden";
    }
    return () => {
      document.removeEventListener("keydown", handleEsc);
      document.body.style.overflow = "";
    };
  }, [open, onClose]);

  if (!open || !mounted) return null;

  return createPortal(
    <div
      ref={overlayRef}
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
      className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/70 backdrop-blur-sm"
      onClick={(e) => {
        if (closeOnBackdrop && e.target === overlayRef.current) onClose();
      }}
    >
      <div
        className={
          fullscreen
            ? "w-[calc(100vw-12px)] h-[calc(100vh-12px)] sm:w-[calc(100vw-24px)] sm:h-[calc(100vh-24px)] max-w-none max-h-none flex flex-col bg-surface-0 ring-1 ring-eve-border/60 rounded-[14px] shadow-2xl overflow-hidden"
            : `w-full ${width} mx-2 sm:mx-4 h-[95vh] sm:h-auto sm:max-h-[85vh] flex flex-col bg-surface-0 ring-1 ring-eve-border/60 rounded-t-[14px] sm:rounded-[14px] shadow-2xl overflow-hidden`
        }
      >
        {/* Header */}
        <div className="flex items-center justify-between px-3 sm:px-4 py-2.5 sm:py-3 border-b border-eve-border/40 shrink-0">
          <h2 id={titleId} className="text-xs sm:text-sm font-semibold text-fg">
            {title}
          </h2>
          <div className="flex items-center gap-1">
            {allowFullscreen && (
              <button
                type="button"
                onClick={() => setFullscreen((v) => !v)}
                aria-label={fullscreen ? "Exit fullscreen" : "Fullscreen"}
                title={fullscreen ? "Exit fullscreen" : "Fullscreen"}
                className="rounded-md p-1.5 text-fg-tertiary transition-colors hover:bg-surface-2 hover:text-fg"
              >
                {fullscreen ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
              </button>
            )}
            {showClose && (
              <button
                onClick={onClose}
                aria-label="Close dialog"
                className="rounded-md p-1.5 text-fg-tertiary transition-colors hover:bg-surface-2 hover:text-fg"
              >
                <X className="h-4 w-4" />
              </button>
            )}
          </div>
        </div>
        {/* Content */}
        <div className="flex-1 min-h-0 overflow-auto">{children}</div>
      </div>
    </div>,
    document.body,
  );
}
