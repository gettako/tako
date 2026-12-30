"use client"

import * as React from "react"
import {
  ArrowSquareOutIcon,
  GitBranchIcon,
  LockIcon,
  MagnifyingGlassIcon,
} from "@phosphor-icons/react"

import { CountBadge } from "@/components/ui/count-badge"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { type SyncedGitRepo } from "@/types/platform"
import { GitHubIcon } from "@/components/settings/git-connect-modal"

interface SyncedReposTableProps {
  repos: SyncedGitRepo[]
}

export function SyncedReposTable({ repos }: SyncedReposTableProps) {
  const [searchQuery, setSearchQuery] = React.useState("")
  const [selectedOrg, setSelectedOrg] = React.useState("all")

  // Filter organizations from repos
  const orgs = React.useMemo(() => {
    const set = new Set<string>()
    repos.forEach((r) => {
      const parts = r.fullName.split("/")
      if (parts[0]) set.add(parts[0])
    })
    return Array.from(set)
  }, [repos])

  const orgOptions: SelectOption[] = React.useMemo(() => {
    return [
      {
        value: "all",
        label: "All orgs",
        description: "All connected repository organizations",
      },
      ...orgs.map((org) => ({
        value: org,
        label: org,
        description: `Repositories belonging to ${org}`,
      })),
    ]
  }, [orgs])

  const filteredRepos = React.useMemo(() => {
    return repos.filter((repo) => {
      const matchesSearch =
        repo.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        repo.fullName.toLowerCase().includes(searchQuery.toLowerCase())
      const matchesOrg =
        selectedOrg === "all" || repo.fullName.startsWith(`${selectedOrg}/`)
      return matchesSearch && matchesOrg
    })
  }, [repos, searchQuery, selectedOrg])

  return (
    <div className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader
        title="Synced repositories"
        badge={<CountBadge>{filteredRepos.length}</CountBadge>}
        description="Repositories synchronized from connected Git integrations. Auto deploy is set per service, not per repository."
        action={
          <div className="flex items-center gap-2">
            <div className="relative">
              <MagnifyingGlassIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                size="sm"
                type="text"
                placeholder="Search..."
                aria-label="Search repositories"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="w-44 border-border pr-3 pl-8 sm:w-56"
              />
            </div>

            {orgs.length > 1 && (
              <SearchableSelect
                size="sm"
                className="w-40"
                value={selectedOrg}
                onChange={(val) => setSelectedOrg(val)}
                options={orgOptions}
                placeholder="Filter org..."
              />
            )}
          </div>
        }
      />

      {/* Repositories Table */}
      <div
        data-slot="panel-table"
        className="-mx-5 -mb-5 overflow-hidden rounded-b-[inherit] border-t border-border sm:-mx-6 sm:-mb-6"
      >
        <div className="overflow-x-auto">
          <table className="table-bleed w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-4 py-2.5 font-semibold">Repository</th>
                <th className="hidden px-4 py-2.5 font-semibold sm:table-cell">
                  Visibility
                </th>
                <th className="px-4 py-2.5 font-semibold">Default branch</th>
                <th className="hidden px-4 py-2.5 font-semibold sm:table-cell">
                  Last synced
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border font-mono text-xs">
              {filteredRepos.length === 0 ? (
                <tr>
                  <td
                    colSpan={4}
                    className="px-4 py-8 text-center font-sans text-xs text-muted-foreground"
                  >
                    {repos.length === 0
                      ? "No repositories synced yet."
                      : "No repositories match your search."}
                  </td>
                </tr>
              ) : (
                filteredRepos.map((repo) => (
                  <tr
                    key={repo.id}
                    className="transition-colors hover:bg-muted/20"
                  >
                    <td className="px-4 py-3 font-semibold text-foreground">
                      <a
                        href={repo.htmlUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="flex items-center gap-2 transition-colors hover:text-primary"
                      >
                        <GitHubIcon className="size-3.5 shrink-0 text-muted-foreground" />
                        <span>{repo.fullName}</span>
                        <ArrowSquareOutIcon className="size-3 text-muted-foreground/60" />
                      </a>
                    </td>

                    <td className="hidden px-4 py-3 sm:table-cell">
                      {repo.isPrivate ? (
                        <span className="inline-flex items-center gap-1 border border-border/50 bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                          <LockIcon className="size-2.5" />
                          <span>Private</span>
                        </span>
                      ) : (
                        <span className="border border-border/50 bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                          Public
                        </span>
                      )}
                    </td>

                    <td className="px-4 py-3 text-muted-foreground">
                      <span className="inline-flex items-center gap-1">
                        <GitBranchIcon className="size-3 text-muted-foreground" />
                        <span>{repo.defaultBranch}</span>
                      </span>
                    </td>

                    <td className="hidden px-4 py-3 text-xs text-muted-foreground sm:table-cell">
                      {repo.updatedAt}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}
