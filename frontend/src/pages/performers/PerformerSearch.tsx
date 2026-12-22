import type { IconDefinition } from "@fortawesome/fontawesome-svg-core";
import {
  faBan,
  faCircleCheck,
  faCircleMinus,
  faEquals,
  faGreaterThan,
  faLessThan,
  faMagnifyingGlass,
  faNotEqual,
} from "@fortawesome/free-solid-svg-icons";
import Countries from "i18n-iso-countries";
import english from "i18n-iso-countries/langs/en.json";
import { pick, sortBy } from "lodash-es";
import { type FC, type FormEvent, useEffect, useMemo, useState } from "react";
import {
  Button,
  Card,
  Col,
  Dropdown,
  Form,
  InputGroup,
  Row,
} from "react-bootstrap";
import { useSearchParams } from "react-router-dom";
import Select from "react-select";
import { ErrorMessage, Icon, TagLink } from "src/components/fragments";
import { List } from "src/components/list";
import PerformerCard from "src/components/performerCard";
import SearchField, { SearchType } from "src/components/searchField";
import StudioSelect from "src/components/studioSelect";
import {
  BreastTypes,
  EthnicityFilterTypes,
  EyeColorTypes,
  GenderFilterTypes,
  HairColorTypes,
} from "src/constants";
import {
  BreastTypeEnum,
  CriterionModifier,
  EthnicityFilterEnum,
  EyeColorEnum,
  GenderFilterEnum,
  HairColorEnum,
  type PerformerQueryInput,
  PerformerSortEnum,
  SortDirectionEnum,
  usePerformer,
  usePerformers,
  useStudio,
} from "src/graphql";
import { formatDisambiguation, performerHref } from "src/utils";
import { PerformerSort } from "./components";
import {
  dateFilterError,
  hasInvalidFilters,
  isNullModifier,
  MAX_FILTER_INTEGER,
  numericFilterError,
  numericFilterMax,
  numericFilterMin,
} from "./searchValidation";

const PER_PAGE = 25;
const RESULT_OPTIONS = ["sort", "direction", "is_favorite"];
type Values = Record<string, string>;

Countries.registerLocale(english);
const countryOptions = [
  { label: "Unknown", value: "" },
  ...sortBy(
    Object.entries(Countries.getNames("en", { select: "alias" })).map(
      ([, countryName]) => ({
        label: countryName,
        value: Countries.getAlpha2Code(countryName, "en") ?? "",
      }),
    ),
    "label",
  ),
];

const comparableModifiers = [
  CriterionModifier.EQUALS,
  CriterionModifier.NOT_EQUALS,
  CriterionModifier.GREATER_THAN,
  CriterionModifier.LESS_THAN,
  CriterionModifier.IS_NULL,
  CriterionModifier.NOT_NULL,
];
const stringModifiers = [
  CriterionModifier.INCLUDES,
  CriterionModifier.EQUALS,
  CriterionModifier.NOT_EQUALS,
  CriterionModifier.IS_NULL,
  CriterionModifier.NOT_NULL,
];
const enumModifiers = [
  CriterionModifier.EQUALS,
  CriterionModifier.NOT_EQUALS,
  CriterionModifier.IS_NULL,
  CriterionModifier.NOT_NULL,
];

const modifierLabels: Record<CriterionModifier, string> = {
  [CriterionModifier.EQUALS]: "equals",
  [CriterionModifier.NOT_EQUALS]: "does not equal",
  [CriterionModifier.GREATER_THAN]: "greater than",
  [CriterionModifier.LESS_THAN]: "less than",
  [CriterionModifier.IS_NULL]: "unpopulated",
  [CriterionModifier.NOT_NULL]: "populated",
  [CriterionModifier.INCLUDES]: "contains",
  [CriterionModifier.INCLUDES_ALL]: "contains all",
  [CriterionModifier.EXCLUDES]: "does not contain",
};

const modifierIcons: Record<CriterionModifier, IconDefinition> = {
  [CriterionModifier.EQUALS]: faEquals,
  [CriterionModifier.NOT_EQUALS]: faNotEqual,
  [CriterionModifier.GREATER_THAN]: faGreaterThan,
  [CriterionModifier.LESS_THAN]: faLessThan,
  [CriterionModifier.IS_NULL]: faCircleMinus,
  [CriterionModifier.NOT_NULL]: faCircleCheck,
  [CriterionModifier.INCLUDES]: faMagnifyingGlass,
  [CriterionModifier.INCLUDES_ALL]: faMagnifyingGlass,
  [CriterionModifier.EXCLUDES]: faBan,
};

interface CriterionFieldProps {
  label: string;
  name: string;
  type?: string;
  values: Values;
  setValue: (name: string, value: string) => void;
  modifiers?: CriterionModifier[];
}

interface ModifierDropdownProps {
  label: string;
  modifier: CriterionModifier;
  modifiers: CriterionModifier[];
  onChange: (modifier: CriterionModifier) => void;
}

const ModifierDropdown: FC<ModifierDropdownProps> = ({
  label,
  modifier,
  modifiers,
  onChange,
}) => (
  <Dropdown>
    <Dropdown.Toggle
      variant="secondary"
      aria-label={`${label} comparison: ${modifierLabels[modifier]}`}
      title={modifierLabels[modifier]}
    >
      <Icon icon={modifierIcons[modifier]} />
    </Dropdown.Toggle>
    <Dropdown.Menu>
      {modifiers.map((option) => (
        <Dropdown.Item
          key={option}
          active={option === modifier}
          onClick={() => onChange(option)}
        >
          {modifierLabels[option]}
        </Dropdown.Item>
      ))}
    </Dropdown.Menu>
  </Dropdown>
);

const CriterionField: FC<CriterionFieldProps> = ({
  label,
  name,
  type = "text",
  values,
  setValue,
  modifiers = comparableModifiers,
}) => {
  const modifier =
    (values[`${name}_modifier`] as CriterionModifier) || modifiers[0];
  const noValue = isNullModifier(modifier);
  const error =
    type === "number"
      ? numericFilterError(
          values[name],
          modifier,
          numericFilterMin(name),
          numericFilterMax(name),
        )
      : name === "birthdate" || name === "deathdate"
        ? dateFilterError(values[name], modifier)
        : undefined;
  return (
    <Form.Group as={Col} sm={6} md={4} lg={3} className="mb-3">
      <Form.Label>{label}</Form.Label>
      <InputGroup>
        <ModifierDropdown
          label={label}
          modifier={modifier}
          modifiers={modifiers}
          onChange={(option) => setValue(`${name}_modifier`, option)}
        />
        <Form.Control
          aria-label={label}
          type={type}
          min={type === "number" ? numericFilterMin(name) : undefined}
          max={type === "number" ? numericFilterMax(name) : undefined}
          step={type === "number" ? 1 : undefined}
          isInvalid={!!error}
          aria-invalid={!!error}
          value={values[name] ?? ""}
          disabled={noValue}
          onChange={(event) => setValue(name, event.currentTarget.value)}
        />
        {error && (
          <Form.Control.Feedback type="invalid">{error}</Form.Control.Feedback>
        )}
      </InputGroup>
    </Form.Group>
  );
};

const toCriterion = (
  values: Values,
  name: string,
  numeric = false,
  defaultModifier = numeric
    ? CriterionModifier.EQUALS
    : CriterionModifier.INCLUDES,
): { value: never; modifier: CriterionModifier } | undefined => {
  const modifier =
    (values[`${name}_modifier`] as CriterionModifier) || defaultModifier;
  const isNull = isNullModifier(modifier);
  if (!isNull && !values[name]) return undefined;
  if (
    numeric &&
    numericFilterError(
      values[name],
      modifier,
      numericFilterMin(name),
      numericFilterMax(name),
    )
  )
    return undefined;
  if (
    (name === "birthdate" || name === "deathdate") &&
    dateFilterError(values[name], modifier)
  )
    return undefined;
  const value = isNull ? "" : values[name] || "";
  return { value: (numeric ? Number(value) : value) as never, modifier };
};

const toEnumCriterion = (values: Values, name: string) => {
  const modifier =
    (values[`${name}_modifier`] as CriterionModifier) ||
    CriterionModifier.EQUALS;
  if (isNullModifier(modifier)) return { modifier };
  if (!values[name]) return undefined;
  return { value: values[name], modifier };
};

const buildInput = (values: Values): PerformerQueryInput => {
  const page = Number(values.page);
  // The API stores the row offset as a signed 32-bit integer.
  const validPage =
    Number.isInteger(page) &&
    page > 0 &&
    (page - 1) * PER_PAGE <= MAX_FILTER_INTEGER;
  return {
    names: values.names || undefined,
    performed_with: values.performed_with || undefined,
    studio_id: values.studio_id || undefined,
    disambiguation: toCriterion(values, "disambiguation"),
    gender: (values.gender as GenderFilterEnum) || undefined,
    birthdate: toCriterion(
      values,
      "birthdate",
      false,
      CriterionModifier.EQUALS,
    ),
    deathdate: toCriterion(
      values,
      "deathdate",
      false,
      CriterionModifier.EQUALS,
    ),
    age: toCriterion(values, "age", true),
    ethnicity: (values.ethnicity as EthnicityFilterEnum) || undefined,
    country: toCriterion(values, "country", false, CriterionModifier.EQUALS),
    eye_color: toEnumCriterion(
      values,
      "eye_color",
    ) as PerformerQueryInput["eye_color"],
    hair_color: toEnumCriterion(
      values,
      "hair_color",
    ) as PerformerQueryInput["hair_color"],
    height: toCriterion(values, "height", true),
    cup_size: toCriterion(values, "cup_size", false, CriterionModifier.EQUALS),
    band_size: toCriterion(values, "band_size", true),
    waist_size: toCriterion(values, "waist_size", true),
    hip_size: toCriterion(values, "hip_size", true),
    breast_type: toEnumCriterion(
      values,
      "breast_type",
    ) as PerformerQueryInput["breast_type"],
    career_start_year: toCriterion(values, "career_start_year", true),
    career_end_year: toCriterion(values, "career_end_year", true),
    is_favorite:
      values.is_favorite === "" || values.is_favorite === undefined
        ? undefined
        : values.is_favorite === "true",
    page: validPage ? page : 1,
    per_page: PER_PAGE,
    sort:
      values.sort === PerformerSortEnum.SHARED_SCENE_COUNT &&
      !values.performed_with
        ? PerformerSortEnum.NAME
        : (values.sort as PerformerSortEnum) || PerformerSortEnum.NAME,
    direction: (values.direction as SortDirectionEnum) || SortDirectionEnum.ASC,
  };
};

const serializeValues = (values: Values) =>
  Object.fromEntries(
    Object.entries(values).filter(([key, value]) => {
      if (!value) return false;
      if (key.endsWith("_modifier")) {
        const fieldName = key.slice(0, -"_modifier".length);
        return isNullModifier(value) || !!values[fieldName];
      }
      return !isNullModifier(values[`${key}_modifier`]);
    }),
  );

const PerformedWithFilter: FC<{
  id: string;
  onChange: (id: string) => void;
}> = ({ id, onChange }) => {
  const { data } = usePerformer({ id }, !id);
  const performer = data?.findPerformer;

  return id ? (
    <TagLink
      title={
        performer ? `${performer.name}${formatDisambiguation(performer)}` : id
      }
      link={performerHref({ id })}
      onRemove={() => onChange("")}
      disabled
    />
  ) : (
    <SearchField
      inputId="advanced-performer-performed-with"
      searchType={SearchType.Performer}
      placeholder="Search for performer"
      onClickPerformer={(selected) => onChange(selected.id)}
    />
  );
};

const StudioFilter: FC<{
  id: string;
  onChange: (id: string) => void;
}> = ({ id, onChange }) => {
  const { data, loading } = useStudio({ id }, !id);
  const studio = data?.findStudio;

  return (
    <StudioSelect
      key={`${id}:${loading}`}
      inputId="advanced-performer-studio"
      initialStudio={studio ?? (id ? { id, name: id } : null)}
      isClearable
      onChange={(selected) => onChange(selected?.id ?? "")}
    />
  );
};

const PerformerSearch: FC = () => {
  const [searchParams, setSearchParams] = useSearchParams();
  const urlValues = useMemo(
    () => Object.fromEntries(searchParams),
    [searchParams],
  );
  // Only changes to applied filters should replace an unfinished form.
  const filters = new URLSearchParams(searchParams);
  filters.delete("page");
  for (const option of RESULT_OPTIONS) filters.delete(option);
  const filterString = filters.toString();
  const appliedFilters = useMemo(
    () => Object.fromEntries(new URLSearchParams(filterString)),
    [filterString],
  );
  const [values, setValues] = useState<Values>(appliedFilters);
  const input = useMemo(() => buildInput(urlValues), [urlValues]);
  const page = input.page ?? 1;

  useEffect(() => setValues(appliedFilters), [appliedFilters]);

  const setPage = (pageNumber: number) => {
    const next = new URLSearchParams(searchParams);
    if (pageNumber === 1) next.delete("page");
    else next.set("page", pageNumber.toString());
    setSearchParams(next);
  };
  const setValue = (name: string, value: string) =>
    setValues((current) => ({ ...current, [name]: value }));

  const invalidInput = hasInvalidFilters(urlValues);
  const { loading, data, error } = usePerformers({ input }, invalidInput);

  const applyFilters = (event: FormEvent) => {
    event.preventDefault();
    if (hasInvalidFilters(values)) return;
    setSearchParams({
      ...serializeValues(values),
      ...pick(urlValues, RESULT_OPTIONS),
    });
  };

  const clearFilters = () => {
    setValues({});
    setSearchParams({});
  };

  const setResultOption = (name: string, value?: string) => {
    const next = new URLSearchParams(searchParams);
    next.delete("page");
    if (value === undefined) next.delete(name);
    else next.set(name, value);
    setSearchParams(next);
  };

  const sort = input.sort ?? PerformerSortEnum.NAME;
  const direction =
    (urlValues.direction as SortDirectionEnum) || SortDirectionEnum.ASC;
  const resultControls = (
    <>
      <PerformerSort
        sort={sort}
        performedWith={input.performed_with ?? undefined}
        direction={direction}
        onSortChange={(value) => setResultOption("sort", value)}
        onDirectionChange={(value) => setResultOption("direction", value)}
      />
      <Form.Group controlId="advanced-performer-favorite">
        <Form.Check
          className="mt-2"
          type="switch"
          label="Only favorites"
          checked={urlValues.is_favorite === "true"}
          onChange={(event) =>
            setResultOption(
              "is_favorite",
              event.currentTarget.checked ? "true" : undefined,
            )
          }
        />
      </Form.Group>
    </>
  );

  return (
    <div className="AdvancedPerformerSearch">
      <h3>Advanced Performer Search</h3>
      <Card className="mb-4">
        <Card.Body>
          <Form onSubmit={applyFilters}>
            <h5>Text and identity</h5>
            <Row>
              <Form.Group as={Col} sm={6} md={4} lg={3} className="mb-3">
                <Form.Label>Name or disambiguation</Form.Label>
                <Form.Control
                  value={values.names ?? ""}
                  onChange={(event) =>
                    setValue("names", event.currentTarget.value)
                  }
                />
              </Form.Group>
              <CriterionField
                label="Disambiguation"
                name="disambiguation"
                values={values}
                setValue={setValue}
                modifiers={stringModifiers}
              />
              <Form.Group as={Col} sm={6} md={4} lg={3} className="mb-3">
                <Form.Label>Country</Form.Label>
                <InputGroup className="country-criterion">
                  <ModifierDropdown
                    label="Country"
                    modifier={
                      (values.country_modifier as CriterionModifier) ||
                      CriterionModifier.EQUALS
                    }
                    modifiers={enumModifiers}
                    onChange={(modifier) =>
                      setValue("country_modifier", modifier)
                    }
                  />
                  <Select
                    className="country-select flex-grow-1"
                    classNamePrefix="react-select"
                    isClearable
                    options={countryOptions}
                    placeholder="Any country"
                    value={
                      countryOptions.find(
                        (country) =>
                          country.value ===
                          (values.country_modifier === CriterionModifier.IS_NULL
                            ? ""
                            : values.country),
                      ) ?? null
                    }
                    onChange={(option) => {
                      setValue("country", option?.value ?? "");
                      if (option?.value === "") {
                        setValue("country_modifier", CriterionModifier.IS_NULL);
                      } else if (!option) {
                        setValue("country_modifier", CriterionModifier.EQUALS);
                      } else if (
                        values.country_modifier === CriterionModifier.IS_NULL ||
                        values.country_modifier === CriterionModifier.NOT_NULL
                      ) {
                        setValue("country_modifier", CriterionModifier.EQUALS);
                      }
                    }}
                  />
                </InputGroup>
              </Form.Group>
              <Form.Group as={Col} sm={6} md={4} lg={3} className="mb-3">
                <Form.Label>Gender</Form.Label>
                <Form.Select
                  value={values.gender ?? ""}
                  onChange={(e) => setValue("gender", e.currentTarget.value)}
                >
                  <option value="">Any</option>
                  {Object.values(GenderFilterEnum).map((value) => (
                    <option key={value} value={value}>
                      {GenderFilterTypes[value]}
                    </option>
                  ))}
                </Form.Select>
              </Form.Group>
              <Form.Group as={Col} sm={6} md={4} lg={3} className="mb-3">
                <Form.Label>Ethnicity</Form.Label>
                <Form.Select
                  value={values.ethnicity ?? ""}
                  onChange={(e) => setValue("ethnicity", e.currentTarget.value)}
                >
                  <option value="">Any</option>
                  {Object.values(EthnicityFilterEnum).map((value) => (
                    <option key={value} value={value}>
                      {EthnicityFilterTypes[value]}
                    </option>
                  ))}
                </Form.Select>
              </Form.Group>
            </Row>

            <h5>Scene relationships</h5>
            <Row>
              <Form.Group
                as={Col}
                sm={6}
                controlId="advanced-performer-performed-with"
                className="mb-3"
              >
                <Form.Label>Performed with</Form.Label>
                <PerformedWithFilter
                  id={values.performed_with ?? ""}
                  onChange={(id) => setValue("performed_with", id)}
                />
              </Form.Group>
              <Form.Group
                as={Col}
                sm={6}
                controlId="advanced-performer-studio"
                className="mb-3"
              >
                <Form.Label>Performed in scene for studio</Form.Label>
                <StudioFilter
                  id={values.studio_id ?? ""}
                  onChange={(id) => setValue("studio_id", id)}
                />
              </Form.Group>
            </Row>

            <h5>Dates and measurements</h5>
            <Row>
              <CriterionField
                label="Birthdate"
                name="birthdate"
                values={values}
                setValue={setValue}
              />
              <CriterionField
                label="Deathdate"
                name="deathdate"
                values={values}
                setValue={setValue}
              />
              {[
                "age",
                "height",
                "band_size",
                "cup_size",
                "waist_size",
                "hip_size",
                "career_start_year",
                "career_end_year",
              ].map((name) => (
                <CriterionField
                  key={name}
                  label={name.replaceAll("_", " ")}
                  name={name}
                  type={name === "cup_size" ? "text" : "number"}
                  values={values}
                  setValue={setValue}
                />
              ))}
            </Row>

            <h5>Appearance</h5>
            <Row>
              {(
                [
                  ["Eye color", "eye_color", EyeColorEnum, EyeColorTypes],
                  ["Hair color", "hair_color", HairColorEnum, HairColorTypes],
                  ["Breast type", "breast_type", BreastTypeEnum, BreastTypes],
                ] as const
              ).map(([label, name, enumType, labels]) => (
                <Form.Group
                  as={Col}
                  sm={6}
                  md={4}
                  lg={3}
                  className="mb-3"
                  key={name}
                >
                  <Form.Label>{label}</Form.Label>
                  <InputGroup>
                    <ModifierDropdown
                      label={label}
                      modifier={
                        (values[`${name}_modifier`] as CriterionModifier) ||
                        CriterionModifier.EQUALS
                      }
                      modifiers={enumModifiers}
                      onChange={(modifier) =>
                        setValue(`${name}_modifier`, modifier)
                      }
                    />
                    <Form.Select
                      aria-label={label}
                      disabled={isNullModifier(values[`${name}_modifier`])}
                      value={
                        isNullModifier(values[`${name}_modifier`])
                          ? ""
                          : (values[name] ?? "")
                      }
                      onChange={(e) => setValue(name, e.currentTarget.value)}
                    >
                      <option value="">Any</option>
                      {Object.values(enumType).map((value) => (
                        <option key={value} value={value}>
                          {(labels as Record<string, string>)[value]}
                        </option>
                      ))}
                    </Form.Select>
                  </InputGroup>
                </Form.Group>
              ))}
            </Row>

            <div className="d-flex gap-2">
              <Button type="submit">Search</Button>
              <Button type="button" variant="secondary" onClick={clearFilters}>
                Clear
              </Button>
            </div>
          </Form>
        </Card.Body>
      </Card>

      {invalidInput && (
        <ErrorMessage error="Correct the invalid filters and search again." />
      )}
      {error && (
        <ErrorMessage error="Failed to load performers. Update the filters or try again." />
      )}
      {invalidInput || error ? (
        <div className="d-flex mt-2 align-items-start flex-wrap">
          {resultControls}
        </div>
      ) : (
        <List
          entityName="performers"
          page={page}
          filters={resultControls}
          setPage={setPage}
          perPage={PER_PAGE}
          loading={loading}
          listCount={data?.queryPerformers.count}
        >
          <Row>
            {data?.queryPerformers.performers.map((performer) => (
              <Col xs="auto" key={performer.id}>
                <PerformerCard performer={performer} />
              </Col>
            ))}
          </Row>
        </List>
      )}
    </div>
  );
};

export default PerformerSearch;
