import { countryFlag, countryName } from "@/lib/adapters"
import { COUNTRY_CENTROIDS } from "@/lib/country-centroids"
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
  country: ["In country", "Not in country"],
  asn: ["In ASN", "Not in ASN"],
}

/** What Tako Pro will add. */
const SOON: SelectOption[] = ["In IP group", "Not in IP group"].map(
  (label) => ({
    value: label,
    label,
    badge: "Pro, soon",
    disabled: true,
  })
)

/** Countries without a centre on the map. Those without a flag come last. */
const SMALL =
  "AI AS AW AX BL BM BQ CC CK CW CX EH FK FM FO GG GI GL GU IM IO JE KI KY MH MP MQ MS NF NR NU PF PN PW SX TC TK TV VG VI".split(
    " "
  )
const NO_FLAG = "AQ BV GF GP GS HM MF NC PM RE SH SJ TF UM WF YT".split(" ")

export const COUNTRIES: SelectOption[] = [
  ...Object.keys(COUNTRY_CENTROIDS),
  ...SMALL,
  ...NO_FLAG,
]
  .map((value) => ({
    value,
    label: countryName(value),
    flag: NO_FLAG.includes(value) ? undefined : countryFlag(value),
  }))
  .sort((a, b) => a.label.localeCompare(b.label))

export const listOf = (value: string): string[] =>
  value.split(",").filter(Boolean)

/** The operator of a condition as one value of a list, such as "not in". */
export const operatorOf = ({
  is,
  not,
}: Pick<FuguCondition, "is" | "not">): string => (not ? `not ${is}` : is)

export function readOperator(value: string): Pick<FuguCondition, "is" | "not"> {
  const is = value.replace(/^not /, "") as FuguCondition["is"]
  return is === value ? { is } : { is, not: true }
}

export function operatorOptions(
  field: FuguField,
  { isPro, denies }: { isPro: boolean; denies: boolean }
): SelectOption[] {
  const both = (is: FuguCondition["is"], pro?: Partial<SelectOption>) => [
    { value: is, label: OPERATORS[is][0], ...pro },
    { value: `not ${is}`, label: OPERATORS[is][1], ...pro },
  ]
  const own = RULE_FIELDS[field].is.flatMap((is) => both(is))
  if (field !== "ip") return own
  const badge = isPro ? (denies ? undefined : "Deny only") : "Pro"
  const pro = badge ? { badge, disabled: true } : undefined
  return [...own, ...both("country", pro), ...both("asn", pro), ...SOON]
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
  return `${RULE_FIELDS[field].label} ${operator} ${describeValue({ field, is, value })}`
}

function describeValue({
  field,
  is,
  value,
}: Pick<FuguCondition, "field" | "is" | "value">): string {
  if (is === "country") return listOf(value).map(countryName).join(", ")
  if (is === "asn") return listOf(value).join(", ")
  return field === "ip" ? shortNetwork(value) : value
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
