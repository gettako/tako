import type { SelectOption } from "@/lib/select-option"
import type {
  FuguCondition,
  FuguField,
  FuguOwnRule,
} from "@/services/fugu.service"

/** What a condition can look at, and an example of it. */
export const RULE_FIELDS: Record<
  FuguField,
  { label: string; example: string; is: FuguCondition["is"][] }
> = {
  ip: {
    label: "Source IP",
    example: "192.0.2.7",
    is: ["equal", "in"],
  },
  path: {
    label: "Path",
    example: "/wp-admin",
    is: ["equal", "below", "contains"],
  },
  host: {
    label: "Host",
    example: "shop.example.com",
    is: ["equal", "contains"],
  },
  user_agent: {
    label: "User agent",
    example: "sqlmap",
    is: ["contains", "equal"],
  },
  method: { label: "Method", example: "POST", is: ["equal"] },
}

const OPERATORS: Record<FuguCondition["is"], [is: string, not: string]> = {
  equal: ["Equals", "Does not equal"],
  contains: ["Contains", "Does not contain"],
  below: ["At or below", "Not at or below"],
  in: ["In CIDR", "Not in CIDR"],
}

/** What Tako Pro will add. */
const PRO_OPERATORS: SelectOption[] = [
  "In IP group",
  "Not in IP group",
  "In country",
  "Not in country",
  "In ASN",
  "Not in ASN",
].map((label) => ({
  value: label,
  label,
  badge: "Pro, soon",
  disabled: true,
}))

/** The operator of a condition as one value of a list, such as "not in". */
export const operatorOf = ({
  is,
  not,
}: Pick<FuguCondition, "is" | "not">): string => (not ? `not ${is}` : is)

export function readOperator(value: string): Pick<FuguCondition, "is" | "not"> {
  const is = value.replace(/^not /, "") as FuguCondition["is"]
  return is === value ? { is } : { is, not: true }
}

export function operatorOptions(field: FuguField): SelectOption[] {
  const own = RULE_FIELDS[field].is.flatMap((is) => [
    { value: is, label: OPERATORS[is][0] },
    { value: `not ${is}`, label: OPERATORS[is][1] },
  ])
  return field === "ip" ? [...own, ...PRO_OPERATORS] : own
}

/** A single address without the length of its network. */
export const shortNetwork = (network: string): string =>
  network.replace(/^([^:]+)\/32$|^(.+)\/128$/, "$1$2")

/** A condition as a person says it: "Path at or below /admin". */
export function describeCondition({
  field,
  is,
  not,
  value,
}: FuguCondition): string {
  const operator = OPERATORS[is][not ? 1 : 0].replace(/^./, (c) =>
    c.toLowerCase()
  )
  return `${RULE_FIELDS[field].label} ${operator} ${field === "ip" ? shortNetwork(value) : value}`
}

/** Where a rule can go: first, or after one of the others. The values count from 0. */
export function positionOptions(
  rules: FuguOwnRule[],
  id: string | undefined
): SelectOption[] {
  const others = rules.filter((rule) => rule.id !== id)
  return [
    { value: "0", label: "First" },
    ...others.map(({ name }, i) => ({
      value: String(i + 1),
      label: i === others.length - 1 ? "Last" : `After ${name}`,
    })),
  ]
}

/** What to ban for a visitor. One with IPv6 usually has a whole /64. */
export const visitorNetwork = (address: string): string =>
  address.includes(":") ? `${address}/64` : address
