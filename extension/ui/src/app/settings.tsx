import {
  peerMessage,
  saveToken as storeToken,
  validToken,
  type ChannelStatus,
} from "@ext/status.ts";
import { ChevronRightIcon } from "lucide-react";
import { useState } from "react";
import type * as React from "react";
import { PageTitle } from "@/components/rail-page";
import { ReleaseNotice } from "@/components/release-notice";
import { ConnectionLabel } from "@/components/status-label";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { toastManager } from "@/components/ui/toast";
import {
  isFirefox,
  setPreference,
  useConnection,
  usePreferences,
  useReleaseCheck,
  useToken,
  useUserScripts,
} from "@/lib/extension";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";

const surface =
  "divide-y divide-border overflow-hidden rounded-[14px] border bg-card bg-clip-padding [&>*]:ms-4";

// A grouped inset list: a caption, then one surface with a row for each item.
function Group({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}): React.ReactElement {
  return (
    <section className="flex flex-col gap-2">
      <h2 className="ps-4 type-group text-muted-foreground">{title}</h2>
      <div className={surface}>{children}</div>
    </section>
  );
}

function Row({
  label,
  description,
  htmlFor,
  children,
}: {
  label: string;
  description?: string;
  htmlFor?: string;
  children: React.ReactNode;
}): React.ReactElement {
  return (
    <div className="flex min-h-13 items-center gap-4 py-3 pe-4">
      <div className="min-w-0 flex-1">
        <label className="font-medium text-sm" htmlFor={htmlFor}>
          {label}
        </label>
        {description && <p className="mt-0.5 text-muted-foreground text-xs">{description}</p>}
      </div>
      {children}
    </div>
  );
}

const masked = (token: string): string => `${token.slice(0, 4)}…${token.slice(-4)}`;

// Encryption of the daemon connection. The fingerprints match the ones that
// omw connection prints, so both ends can be compared.
function ChannelRow({ channel }: { channel: ChannelStatus }): React.ReactElement {
  const { t } = useI18n();
  if (!channel.encrypted)
    return (
      <Row
        label={t("channelLabel")}
        description={
          channel.error ? t("channelFailed", { reason: channel.error }) : t("channelPlain")
        }
      >
        <span>{t("channelOff")}</span>
      </Row>
    );
  return (
    <Row label={t("channelLabel")} description={t("channelEncrypted")}>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt className="text-muted-foreground">{t("channelExtensionKey")}</dt>
        <dd className="font-mono">{channel.extensionKey}</dd>
        <dt className="text-muted-foreground">{t("channelDaemonKey")}</dt>
        <dd className="font-mono">{channel.daemonKey}</dd>
      </dl>
    </Row>
  );
}

function TokenRow(): React.ReactElement {
  const { t } = useI18n();
  const token = useToken();
  const [value, setValue] = useState("");
  const invalid = value !== "" && !validToken(value.trim());
  const saveToken = async (next: string): Promise<void> => {
    await storeToken(next);
    setValue("");
    toastManager.add({ title: t("tokenUpdated"), type: "success" });
  };
  return (
    <div className="flex flex-col gap-3 py-3 pe-4">
      <div>
        <label className="font-medium text-sm" htmlFor="token">
          {t("tokenLabel")}
        </label>
        <p className="mt-0.5 text-muted-foreground text-xs">
          {token ? t("tokenSaved", { token: masked(token) }) : t("tokenEmpty")}
        </p>
      </div>
      <form
        className="flex items-center gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          void saveToken(value.trim());
        }}
      >
        <Input
          aria-invalid={invalid || undefined}
          autoComplete="off"
          className="font-mono"
          id="token"
          onChange={(event) => setValue(event.target.value)}
          placeholder={t("tokenPlaceholder")}
          spellCheck={false}
          type="password"
          value={value}
        />
        <Button disabled={!validToken(value.trim())} type="submit" variant="outline">
          {t("save")}
        </Button>
      </form>
    </div>
  );
}

export function Settings(): React.ReactElement {
  const { t } = useI18n();
  const connection = useConnection();
  const versions = connection?.versions;
  const preferences = usePreferences();
  const releaseCheck = useReleaseCheck();
  const cache = releaseCheck?.releaseCache;
  const checksEnabled = releaseCheck !== undefined && releaseCheck.checkForReleases !== false;
  const token = useToken();
  const [scripts, requestScripts] = useUserScripts();
  const [advanced, setAdvanced] = useState(false);
  return (
    <>
      <PageTitle title={t("settingsTitle")} />
      <div className="flex flex-col gap-7">
        <Group title={t("groupConnection")}>
          <Row label={t("status")}>
            {connection && <ConnectionLabel state={connection.state} />}
          </Row>
          {versions && (
            <Row label={t("peerVersions")} description={t(peerMessage(versions))}>
              <span>
                {versions.extension} / {versions.daemon ?? "?"}
              </span>
            </Row>
          )}
          {connection?.channel && <ChannelRow channel={connection.channel} />}
          <Row description={t("pauseDescription")} htmlFor="paused" label={t("pauseLabel")}>
            <Switch
              checked={connection?.state === "paused"}
              disabled={!token}
              id="paused"
              onCheckedChange={(paused) => void chrome.storage.local.set({ paused })}
            />
          </Row>
        </Group>
        <Group title={t("releaseGroup")}>
          <Row
            description={t("releaseCheckDescription")}
            htmlFor="release-check"
            label={t("releaseCheckLabel")}
          >
            <Switch
              checked={checksEnabled}
              disabled={!releaseCheck}
              id="release-check"
              onCheckedChange={(enabled) =>
                void chrome.storage.local.set({ checkForReleases: enabled })
              }
            />
          </Row>
          {checksEnabled && (
            <div className="flex flex-col gap-2 py-3 pe-4">
              {cache?.unavailable ? (
                <p className="text-muted-foreground text-xs" role="status">
                  {cache.latest
                    ? t("releaseUnavailableCached", { version: cache.latest })
                    : t("releaseUnavailable")}
                </p>
              ) : cache?.latest ? (
                <p className="text-muted-foreground text-xs" role="status">
                  {t("releaseLatest", { version: cache.latest })}
                </p>
              ) : (
                <p className="text-muted-foreground text-xs" role="status">
                  {t("releaseWaiting")}
                </p>
              )}
              <ReleaseNotice check={releaseCheck} daemon={versions?.daemon} />
            </div>
          )}
        </Group>
        <Group title={t("groupPages")}>
          <Row description={t("activityDescription")} htmlFor="activity" label={t("activityLabel")}>
            <Switch
              checked={preferences?.activityLayer ?? true}
              id="activity"
              onCheckedChange={(on) => void setPreference("activityLayer", on)}
            />
          </Row>
          <Row description={t("adblockDescription")} htmlFor="adblock" label={t("adblockLabel")}>
            <Switch
              checked={preferences?.adblock ?? false}
              id="adblock"
              onCheckedChange={(on) => void setPreference("adblock", on)}
            />
          </Row>
          {isFirefox && (
            <Row description={t("scriptsDescription")} label={t("scriptsLabel")}>
              {scripts ? (
                <span className="text-muted-foreground text-sm">{t("allowed")}</span>
              ) : (
                <Button id="user-scripts" onClick={requestScripts} size="sm" variant="outline">
                  {t("allowScripts")}
                </Button>
              )}
            </Row>
          )}
        </Group>
        <Collapsible onOpenChange={setAdvanced} open={advanced}>
          <CollapsibleTrigger className="flex items-center gap-1 rounded-sm ps-4 type-group text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring">
            {t("groupAdvanced")}
            <ChevronRightIcon
              aria-hidden
              className={cn("size-3.5 transition-transform", advanced && "rotate-90")}
            />
          </CollapsibleTrigger>
          <CollapsiblePanel>
            <div className={cn(surface, "mt-2")}>
              <TokenRow />
              <Row description={t("forgetDescription")} label={t("forgetLabel")}>
                <Button
                  disabled={!token}
                  onClick={() => void chrome.storage.local.remove(["token", "paused"])}
                  size="sm"
                  variant="destructive-outline"
                >
                  {t("forget")}
                </Button>
              </Row>
            </div>
          </CollapsiblePanel>
        </Collapsible>
      </div>
    </>
  );
}
