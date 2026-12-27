import { t } from "@/i18n";

import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "ZephyrRT",
  version: packageJson.version,
  copyright: `© ${currentYear}, ZephyrRT.`,
  meta: {
    title: t("ZephyrRT — Offensive Security Console"),
    description: t("ZephyrRT, an improved ARTEX — self-hosted multi-agent offensive security console"),
  },
};
