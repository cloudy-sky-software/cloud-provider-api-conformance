<!-- Copyright (c) 2026 Cloudy Sky Software -->

# Pulumi Resource Provider API Conformance

This repository contains a conformance test and guidelines that describe how resource providers can ensure a highly-compliant OpenAPI document in order to generate native [Pulumi providers](./pulumi.md). Native Pulumi providers are Pulumi SDKs that rely on the provider's API and communicate with them using HTTP requests.

Following the guidelines outlined in this repository ensures that [`pulschema`](https://github.com/cloudy-sky-software/pulschema) is able to consistently and predictably transform the resource provider's OpenAPI document to a Pulumi JSON schema document with little to no modifications required, except when conformance tests fail and changes at the source of the OpenAPI doc are not possible for any reason.

Generating a Pulumi JSON schema is the entrypoint to being able to generate Pulumi provider SDKs using [crosscode](https://www.pulumi.com/crosscode/).

## Run the conformance check

With Go 1.27 or newer, from the repository root:

```sh
go test ./...
go build -o conformance .
./conformance -report report.json testdata/projects.yaml > report.txt
./conformance -report reuse.json testdata/reuse.yaml
```

Pass one bundled OpenAPI 3 YAML or JSON file. The CLI validates it with
[kin-openapi](https://github.com/getkin/kin-openapi) (external `$ref`s disabled),
then checks every operation under `paths` for a nonblank, unique `operationId`.
IDs are case-sensitive. The additional ID check does not inspect callbacks or webhooks.

Use `-report <file>` before the input to also write JSON. The file is replaced
on each run, including on load or validation errors. `errors` contains diagnostic
strings; `resources` maps collection paths to operations, and `ungrouped` lists
remaining operations. `recommendations` suggests component references for
inline objects, for example:

```json
{
  "location": "/components/schemas/Customer/properties/home",
  "reuse": "#/components/schemas/Address"
}
```

`location` is a JSON Pointer into the spec. Matching requires the same nonempty
set of property names and types, including nested objects and array items.
Descriptions, required flags, formats and constraints are ignored, so review
these differences before replacing a schema. The check skips composed types
(`oneOf`, `anyOf`, `allOf`) and does not recommend replacing existing `$ref`s.
Recommendations never change the exit status.

- **0:** checks passed; the text report goes to stdout, even if no resources matched.
- **1:** load, validation, operation ID or output error. Diagnostics go to stderr;
  validation failures leave stdout empty and skip predictions and recommendations.
- **2:** invalid arguments. Usage goes to stderr.

### Explore diagnostics offline

```sh
./conformance -html projects.html -report projects.json testdata/projects.yaml
```

Open `projects.html` in a browser with JavaScript enabled. The file embeds the
results, CSS and vanilla JavaScript. It works offline without a server or the
JSON file. Treat the HTML as sensitive if the diagnostics contain private data.

- Select **Checks passed** or **Validation failed** to see the validation rules.
  Press Escape or click outside the popover to dismiss it.
- **Theme** follows your system by default. Select **Light** (Nord Snow Storm)
  or **Dark** (Nord Polar Night) to override it, or **System** to follow it again.
- Toggle the count cards to select errors, recommendations, predicted resources
  or ungrouped operations. Counts show the totals before filtering.
- Search by path, operation ID or message. A matching resource counts as one
  result and includes the whole collection. Expand or collapse it by its path.
- Choose **Open JSON** to inspect another `-report` file locally. You can also
  open the repository's [templates/report.html](templates/report.html) directly for this purpose.

The **API spec stats** tab reads `apiSpecStats` from the report:

| JSON field | What it includes |
| --- | --- |
| `pathCount` | Distinct entries under `paths`, not operations. Multiple methods on a path count once. |
| `schemaCount` | Named entries in `components.schemas`, including aliases but not inline schemas. |
| `securitySchemes` | Declared `components.securitySchemes` sorted by name, with type and HTTP scheme when available. These are definitions, not a list of requirements for each operation. |
| `serverUrls` | Top-level `servers` URLs in declaration order, preserving relative URLs and variables. No default URL or per-operation overrides are added. |

Stats are included when the spec loads, even if validation fails. Empty lists
mean none were declared. Older reports and load failures have no stats; the
viewer keeps diagnostics available and marks stats as unavailable.

`-html` and `-report` are independent. Use different output paths. Both are
written on validation failure as well as success; exit codes are unchanged.

### Reading the predictions

Example from the [sample report](testdata/projects.txt):

```text
Predicted resources:
/projects
  GET /projects (listProjects)
  POST /projects (createProject)
  PATCH /projects/{projectId} (updateProject)
  PUT /projects/{projectId} (replaceProject)
/projects/{projectId}/keys
  POST /projects/{projectId}/keys (issueKey)
  DELETE /projects/{projectId}/keys/{keyId} (revokeKey)
```

A prediction pairs GET or POST on a collection with PATCH, PUT or DELETE
exactly one `{parameter}` segment below it. The collection must end in a
literal segment without a colon. Ancestor parameter names and slashes must
match exactly. Other operations, including item reads and actions such as
`POST /projects/{projectId}/archive`, appear under **Ungrouped operations**.

### Action invoke candidates

An ungrouped `POST`, `PATCH`, `PUT` or `DELETE` with no other mutation or
`GET` on its path gets an **Action invoke candidate** badge and the optional
JSON field `actionInvokeCandidate: true`. A direct item `GET` also rules out
a collection candidate. Search for `action invoke` to see tagged operations,
or focus the help button beside **Ungrouped operations** for setup instructions.
Older JSON files still open but need regeneration to include the tags.

[Action invokes](https://github.com/cloudy-sky-software/pulschema#action-invokes)
expose standalone mutations as Pulumi functions instead of managed resources.
Set `ProcessMutationOnlyResourcesAsInvokes: new(true)` on `pkg.OpenAPIContext`
before calling `GatherResourcesFromAPI`. Pulschema checks the generated token,
not just the path: it requires exactly one mutation mapping and no read, and
skips tokens in `AllowedResourcesWithoutReadEndpoint`. The provider must
dispatch the function using the generated `crudMap` mapping.

These are hints, not validation failures. The CLI does not inspect response
shapes to distinguish a list from an action, enforce the remaining design
guidelines below, or guarantee successful provider generation.

## Conformance

- Ensure the OpenAPI doc is free of validation errors
- Give every operation a nonblank, unique `operationId`
- Well-designed REST API that follows a proper resource model
  - https://www.thoughtworks.com/insights/blog/rest-api-design-resource-modeling
  - https://restfulapi.net/resource-naming/
- Use `OneOf` schema with a discriminator instead of `AnyOf`
- Define enums as reusable schema refs instead of inline enums
- Mark read-only properties using the `readOnly` attribute

## Deciding Between GraphQL vs. REST API

Are you having discussions about whether or not your public API should be based on
GraphQL or REST? Then this is for you.

**tl;dr;** Choose REST API if you want to be able to generate SDKs for use with
infrastructure automation platforms. In some cases, you may want to have both.
Probably because your own client applications may use the GraphQL API. You might
be interested in describing your API spec using Microsoft's [TypeSpec](https://microsoft.github.io/typespec/)
which allows you to emit OpenAPI and GraphQL schema
docs from a single source.

The decision of whether or not you should choose GraphQL for any
number of reasons is out-of-scope for this document.
You'll have to do the due dilligence to see if it's the right fit for your
product. That said, GraphQL can be great for fields of applications that
are able to take advantage of the granularity in the request payload.

However, GraphQL lacks proper semantics that indicate the type of
action being performed. That is, in GraphQL, every non-query (read)
is simply a mutation. The only way to identify what _type_ of mutation
an operation is, is by looking at the name of the operation. There are
no standards for naming operations. While it's possible to solve that
by agreeing upon standard naming convention for operations, there is
still the problem of associating the mutations with each other.
That is, there is no way to know when a group of mutations
belong to a specific resource. By contrast, in a REST API,
all mutations for a resource can be easily identified by
the request URI path. REST by design operates at a
resource level. Hence, why it makes it perfect for
infrastructure automation platforms like Pulumi.

