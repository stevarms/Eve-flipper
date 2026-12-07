import * as Popover from "@radix-ui/react-popover";
import { Coffee, ExternalLink, Info, MessageCircle, Users } from "lucide-react";
import { useI18n } from "@/lib/i18n";

/**
 * Project links (source, donations, supporters, Discord) in one menu, so the
 * top bar keeps its room for the things you check while trading.
 */
export function AboutMenu({ donationURL, onShowPatrons }: { donationURL: string; onShowPatrons: () => void }) {
  const { t } = useI18n();
  const item =
    "flex w-full items-center gap-2.5 rounded-md px-2.5 py-1.5 text-left text-[13px] text-fg-secondary transition-colors hover:bg-surface-3 hover:text-fg";
  return (
    <Popover.Root>
      <Popover.Trigger asChild>
        <button
          type="button"
          className="flex h-7 w-7 items-center justify-center rounded-md text-fg-tertiary transition-colors hover:bg-surface-2 hover:text-fg-secondary"
          aria-label={t("navAbout")}
          title={t("navAbout")}
        >
          <Info className="h-4 w-4" />
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          align="start"
          sideOffset={6}
          className="z-50 min-w-[200px] rounded-lg border border-eve-border-light bg-surface-2 p-1 shadow-[0_8px_24px_rgba(0,0,0,0.5)]"
        >
          <a className={item} href="https://github.com/ilyaux/Eve-flipper" target="_blank" rel="noreferrer">
            <ExternalLink className="h-4 w-4" /> GitHub
          </a>
          <a className={item} href={donationURL} target="_blank" rel="noreferrer">
            <Coffee className="h-4 w-4" /> {t("supportDonation")}
          </a>
          <Popover.Close asChild>
            <button type="button" className={item} onClick={onShowPatrons}>
              <Users className="h-4 w-4" /> {t("patronsOpenList")}
            </button>
          </Popover.Close>
          <a className={item} href="https://discord.gg/rnR2bw6XXX" target="_blank" rel="noreferrer">
            <MessageCircle className="h-4 w-4" /> Discord
          </a>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
