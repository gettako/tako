/** What a write to the server did, for the toast. The first match wins. */
const MESSAGES: [method: string, path: RegExp, message: string][] = [
  ["POST", /^\/projects$/, "Project created"],
  ["PATCH", /^\/projects\/[^/]+$/, "Project saved"],
  ["DELETE", /^\/projects\/[^/]+$/, "Project deleted"],

  ["POST", /^\/services$/, "Service created"],
  ["PATCH", /^\/services\/[^/]+(\/ops)?$/, "Service saved"],
  ["PUT", /^\/services\/[^/]+\/env$/, "Service saved"],
  ["DELETE", /^\/services\/[^/]+$/, "Service deleted"],
  ["POST", /^\/services\/[^/]+\/deploy$/, "Deploy started"],
  ["POST", /^\/deployments\/[^/]+\/rollback$/, "Rollback started"],
  ["POST", /^\/deployments\/[^/]+\/cancel$/, "Deploy cancelled"],
  ["POST", /^\/services\/[^/]+\/move$/, "Service moved"],
  ["POST", /^\/services\/[^/]+\/move-node$/, "Move started"],
  ["PUT", /^\/services\/[^/]+\/domains\/[^/]+\/auth$/, "Domain login saved"],
  ["PUT", /^\/services\/[^/]+\/fugu$/, "Fugu settings saved"],
  ["PUT", /^\/services\/[^/]+\/icon$/, "Icon updated"],
  ["POST", /^\/services\/[^/]+\/icon\/refresh$/, "Icon refreshed"],
  ["DELETE", /^\/services\/[^/]+\/icon$/, "Icon reset"],
  ["POST", /^\/services\/[^/]+\/crons$/, "Cron job created"],
  ["PATCH", /^\/services\/[^/]+\/crons\/[^/]+$/, "Cron job saved"],
  ["DELETE", /^\/services\/[^/]+\/crons\/[^/]+$/, "Cron job deleted"],
  ["POST", /^\/services\/[^/]+\/crons\/[^/]+\/run$/, "Cron job started"],
  ["PUT", /^\/services\/[^/]+\/backup$/, "Backup plans saved"],
  ["POST", /^\/services\/[^/]+\/backup$/, "Backup started"],
  ["POST", /^\/services\/[^/]+\/backup\/restore$/, "Restore started"],
  [
    "POST",
    /^\/services\/[^/]+\/volume-backups\/configs$/,
    "Backup schedule created",
  ],
  ["PUT", /\/volume-backups\/configs\/[^/]+$/, "Backup schedule saved"],
  ["DELETE", /\/volume-backups\/configs\/[^/]+$/, "Backup schedule deleted"],
  ["POST", /\/volume-backups\/trigger$/, "Backup started"],
  ["POST", /\/volume-backups\/[^/]+\/restore$/, "Restore started"],
  ["DELETE", /\/volume-backups\/[^/]+$/, "Backup deleted"],

  ["PUT", /^\/nodes\/[^/]+\/location$/, "Node location saved"],
  ["DELETE", /^\/nodes\/[^/]+\/location$/, "Node location cleared"],
  ["PATCH", /^\/nodes\/[^/]+$/, "Node saved"],
  ["DELETE", /^\/nodes\/[^/]+$/, "Node removed"],
  ["POST", /^\/nodes\/[^/]+\/drain$/, "Drain started"],
  ["DELETE", /^\/nodes\/[^/]+\/drain$/, "Drain ended"],
  ["POST", /^\/nodes\/[^/]+\/prune$/, "Docker cache pruned"],
  ["PUT", /^\/nodes\/[^/]+\/deploy-limits$/, "Deploy limits saved"],
  ["POST", /^\/nodes\/[^/]+\/fugu$/, "Fugu installation started"],
  ["DELETE", /^\/nodes\/[^/]+\/fugu$/, "Fugu uninstalled"],
  ["PUT", /^\/fugu$/, "Retention saved"],
  ["POST", /^\/fugu\/events\/forget$/, "Caught requests deleted"],
  ["PUT", /^\/fugu\/pro\/api\/licence$/, "Licence saved"],
  ["PUT", /^\/fugu\/pro\/api\/settings$/, "Tako Pro settings saved"],
  ["POST", /^\/fugu\/pro\/api\/list$/, "Licence list updated"],
  ["POST", /^\/fugu\/pro\/api\/dismissals$/, "Finding dismissed"],
  ["PUT", /^\/nodes\/[^/]+\/traefik\/files\/[^/]+$/, "File saved"],
  ["DELETE", /^\/nodes\/[^/]+\/traefik\/files\/[^/]+$/, "File deleted"],
  ["POST", /^\/nodes\/[^/]+\/traefik\/reload$/, "Traefik reloaded"],

  ["PUT", /^\/settings\/user_invites$/, "Invites saved"],
  ["PUT", /^\/settings\/synced_repos$/, "Auto-deploy saved"],
  ["PUT", /^\/settings\/[^/]+$/, "Settings saved"],
  ["PUT", /^\/alerts\/rules$/, "Alert rules saved"],
  ["POST", /^\/backups\/snapshot$/, "Snapshot created"],
  ["PATCH", /^\/backups\/snapshots\/[^/]+$/, "Snapshot saved"],
  ["DELETE", /^\/backups\/snapshots\/[^/]+$/, "Snapshot deleted"],
  ["POST", /^\/registries$/, "Registry added"],
  ["DELETE", /^\/registries\/[^/]+$/, "Registry deleted"],
  ["POST", /^\/git\/repos\/[^/]+\/auto-deploy$/, "Auto-deploy saved"],
  [
    "POST",
    /^\/(git\/repos|github\/installations)\/sync$/,
    "Repositories synced",
  ],
  ["DELETE", /^\/github\/app$/, "GitHub disconnected"],

  ["PUT", /^\/auth\/profile$/, "Profile saved"],
  ["PUT", /^\/auth\/password$/, "Password changed"],
  ["PUT", /^\/auth\/2fa$/, "Two-factor settings saved"],
  ["PUT", /^\/auth\/avatar$/, "Profile image updated"],
  ["DELETE", /^\/auth\/avatar$/, "Profile image removed"],
  ["POST", /^\/auth\/passkeys$/, "Passkey added"],
  ["DELETE", /^\/auth\/passkeys\/[^/]+$/, "Passkey removed"],
  ["POST", /^\/auth\/sessions\/revoke-others$/, "Other sessions signed out"],
  ["DELETE", /^\/auth\/sessions\/[^/]+$/, "Session signed out"],
  ["PUT", /^\/auth\/users\/[^/]+\/role$/, "Role saved"],
  ["DELETE", /^\/auth\/users\/[^/]+$/, "User removed"],
]

/** Undefined for reads, checks and sign-in, which show their own result. */
export function actionMessage(
  method: string,
  path: string
): string | undefined {
  const [pathname] = path.split("?")
  return MESSAGES.find(
    ([verb, pattern]) => verb === method.toUpperCase() && pattern.test(pathname)
  )?.[2]
}
