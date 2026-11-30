import debounce from "p-debounce";
import { useMemo, useState } from "react";
import type { GroupBase } from "react-select";
import AsyncSelect from "react-select/async";

const WIKIDATA_API = "https://www.wikidata.org/w/api.php";
const QID = /^Q[1-9][0-9]{0,19}$/;
const CACHE_DURATION = 5 * 60_000;
const REQUEST_SPACING = 1_000;
const DEFAULT_BACKOFF = 60_000;

const INSTITUTION_TYPES = [
  "Q5",
  "Q43229",
  "Q3918",
  "Q4315006",
  "Q1371037",
  "Q45400320",
  "Q33506",
  "Q207694",
  "Q3146899",
  "Q11812394",
  "Q41176",
];

const PLACE_GROUPS = [
  {
    label: "Neighborhoods and boroughs",
    types: ["Q123705"],
    description:
      /^(?:neighbou?rhood|borough|suburb|city district|urban district)\b/i,
  },
  {
    label: "Cities, towns and villages",
    types: ["Q486972", "Q515", "Q3957", "Q532", "Q1093829"],
    description:
      /^(?:capital|city|town|village|hamlet|human settlement|unincorporated community|census-designated place)\b/i,
  },
  {
    label: "Municipalities, counties and districts",
    types: ["Q15284", "Q28575", "Q2198484"],
    description:
      /^(?:municipality|municipal district|county|parish|district|commune)\b/i,
  },
  {
    label: "States, provinces and regions",
    types: ["Q835714", "Q56061", "Q19953632"],
    description:
      /^(?:administrative (?:division|region)|province|state of|region|oblast|prefecture|territory)\b/i,
  },
  {
    label: "Countries",
    types: ["Q6256", "Q3624078", "Q3024240"],
    description: /^(?:country|sovereign state)\b/i,
  },
];

// GeoNames and heads of government cover many settlements and regions with
// country-specific classes. Explicit classes cover undivided and former states.
const PLACE_STATEMENTS = [
  `haswbstatement:P1566|P6|${PLACE_GROUPS.flatMap(({ types }) => types.map((qid) => `P31=${qid}`)).join("|")}`,
  `-haswbstatement:${INSTITUTION_TYPES.map((qid) => `P31=${qid}`).join("|")}`,
].join(" ");

type Place = {
  value: string;
  label: string;
  description?: string;
};

type SearchResponse = {
  query?: { pages?: { title: string; index?: number }[] };
};

type PlaceGroup = GroupBase<Place>;

type EntityResponse = {
  entities?: Record<
    string,
    {
      labels?: { en?: { value: string } };
      descriptions?: { en?: { value: string } };
      claims?: {
        P31?: {
          rank?: string;
          mainsnak?: { datavalue?: { value?: { id?: string } } };
        }[];
      };
    }
  >;
};

const results = new Map<string, { places: PlaceGroup[]; expires: number }>();
let nextRequestAt = 0;
let retryAt = 0;
let inFlight: Promise<PlaceGroup[]> | undefined;

function pauseSearch(response: Response) {
  const retryAfter = response.headers.get("Retry-After");
  let delay = DEFAULT_BACKOFF;
  if (retryAfter) {
    const providedDelay = /^\d+$/.test(retryAfter)
      ? Number(retryAfter) * 1_000
      : Date.parse(retryAfter) - Date.now();
    if (Number.isFinite(providedDelay)) {
      delay = Math.max(delay, providedDelay);
    }
  }
  retryAt = Date.now() + delay;
}

async function wikidataRequest<T>(params: Record<string, string>): Promise<T> {
  await waitForRequestSlot();
  nextRequestAt = Date.now() + REQUEST_SPACING;
  const query = new URLSearchParams({
    ...params,
    origin: "*",
    format: "json",
    maxlag: "5",
  });
  const response = await fetch(`${WIKIDATA_API}?${query}`, {
    credentials: "omit",
    signal: AbortSignal.timeout(10_000),
  });
  if (response.status === 429 || response.status === 503) {
    pauseSearch(response);
  }
  if (!response.ok) throw new Error("Wikidata search failed");

  const data: T & { error?: { code: string } } = await response.json();
  if (data.error) {
    if (["maxlag", "ratelimited"].includes(data.error.code)) {
      pauseSearch(response);
    }
    throw new Error("Wikidata search failed");
  }
  return data;
}

async function waitForRequestSlot() {
  const wait = nextRequestAt - Date.now();
  if (wait > 0) await new Promise((resolve) => setTimeout(resolve, wait));
  if (Date.now() < retryAt) throw new Error("Wikidata search is paused");
}

async function requestPlaces(
  term: string,
  isCurrent: () => boolean,
): Promise<PlaceGroup[]> {
  const name = term.replace(/["\\@]/g, " ").trim();
  if (!/[\p{L}\p{N}]/u.test(name)) return [];
  const matches = await wikidataRequest<SearchResponse>({
    action: "query",
    formatversion: "2",
    generator: "search",
    gsrnamespace: "0",
    gsrlimit: "12",
    gsrsearch: `inlabel:"${name}@en" ${PLACE_STATEMENTS}`,
    gsrsort: "relevance",
  });
  const ids = (matches.query?.pages ?? [])
    .filter((item) => QID.test(item.title))
    .sort((a, b) => (a.index ?? 0) - (b.index ?? 0))
    .map((item) => item.title);
  if (!ids.length || !isCurrent()) return [];
  const details = await wikidataRequest<EntityResponse>({
    action: "wbgetentities",
    ids: ids.join("|"),
    props: "labels|descriptions|claims",
    languages: "en",
    languagefallback: "1",
  });
  const groups = PLACE_GROUPS.map(({ label }) => ({
    label,
    options: [] as Place[],
  }));
  for (const value of ids) {
    const item = details.entities?.[value];
    if (!item) continue;
    const types = (item.claims?.P31 ?? [])
      .filter((claim) => claim.rank !== "deprecated")
      .map((claim) => claim.mainsnak?.datavalue?.value?.id);
    if (INSTITUTION_TYPES.some((type) => types.includes(type))) continue;
    const description = item.descriptions?.en?.value ?? "";
    const geographicDescription = description.replace(/^former\s+/i, "");
    const isCountry = PLACE_GROUPS.at(-1)?.types.some((type) =>
      types.includes(type),
    );
    const groupIndex = isCountry
      ? PLACE_GROUPS.length - 1
      : PLACE_GROUPS.findIndex(
          (group) =>
            group.description.test(geographicDescription) ||
            group.types.some((type) => types.includes(type)),
        );
    if (groupIndex < 0) continue;
    groups[groupIndex].options.push({
      value,
      label: item.labels?.en?.value ?? value,
      description,
    });
  }
  return groups.filter((group) => group.options.length);
}

async function searchPlaces(term: string, isCurrent: () => boolean) {
  const key = term.toLowerCase();
  const cached = results.get(key);
  if (cached && cached.expires > Date.now()) return cached.places;
  while (inFlight) {
    await inFlight.catch(() => undefined);
  }
  if (!isCurrent()) return [];
  const refreshed = results.get(key);
  if (refreshed && refreshed.expires > Date.now()) return refreshed.places;

  inFlight = requestPlaces(term, isCurrent);
  try {
    const places = await inFlight;
    if (!isCurrent()) return [];
    if (results.size >= 50) {
      const oldest = results.keys().next().value;
      if (oldest !== undefined) results.delete(oldest);
    }
    results.set(key, { places, expires: Date.now() + CACHE_DURATION });
    return places;
  } finally {
    inFlight = undefined;
  }
}

interface Props {
  value?: string | null;
  onChange: (qid: string | null) => void;
  onBlur: () => void;
  invalid: boolean;
}

export function BirthplaceSelect({ value, onChange, onBlur, invalid }: Props) {
  const [selection, setSelection] = useState<Place | null>(null);
  const [failed, setFailed] = useState(false);
  const loadOptions = useMemo(() => {
    let latest = 0;
    const lookup = debounce(async (input: string, request: number) => {
      const term = input.trim();
      const qid = term.toUpperCase();
      if (QID.test(qid)) return [{ value: qid, label: qid }];
      if (term.length < 3 || term.length > 100) return [];
      const isCurrent = () => request === latest;
      try {
        return await searchPlaces(term, isCurrent);
      } catch {
        if (isCurrent()) setFailed(true);
        return [];
      }
    }, 350);
    return (input: string) => {
      setFailed(false);
      return lookup(input, ++latest);
    };
  }, []);

  return (
    <AsyncSelect<Place, false, PlaceGroup>
      inputId="birthplace_qid"
      aria-invalid={invalid}
      classNamePrefix="react-select"
      value={
        selection && selection.value === value
          ? selection
          : value
            ? { value, label: value }
            : null
      }
      loadOptions={loadOptions}
      onChange={(place) => {
        setSelection(place);
        onChange(place?.value ?? null);
      }}
      onBlur={onBlur}
      isClearable
      placeholder="Search Wikidata or enter a QID"
      formatOptionLabel={(place, { context }) =>
        context === "menu" && place.description ? (
          <>
            <div>{place.label}</div>
            <small>{place.description}</small>
          </>
        ) : (
          place.label
        )
      }
      noOptionsMessage={({ inputValue }) => {
        if (failed) {
          return Date.now() < retryAt
            ? "Wikidata is rate limiting searches. Try again later or enter a QID."
            : "Wikidata search is unavailable. You can still enter a QID.";
        }
        return inputValue.trim().length < 3
          ? "Enter at least three characters"
          : "No places found";
      }}
    />
  );
}
