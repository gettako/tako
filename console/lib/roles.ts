import { USER_ROLE, type UserRole } from "@/types/platform"

export function isAdminRole(role: UserRole): boolean {
  return role === USER_ROLE.ADMIN || role === USER_ROLE.OWNER
}
