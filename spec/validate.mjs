import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { isDeepStrictEqual } from "node:util";
import Ajv2020 from "ajv/dist/2020.js";

const here = import.meta.dirname;
const load = (dir, name) => JSON.parse(readFileSync(join(here, dir, name), "utf8"));

// Conditional branches require members their own subschema does not declare.
const ajv = new Ajv2020({ allErrors: true, strict: true, strictRequired: false });
for (const name of readdirSync(join(here, "schema"))) ajv.addSchema(load("schema", name));
const valid = ajv.getSchema("https://shutthegoatup.com/mayi/0.1/cases.schema.json");

const files = readdirSync(join(here, "cases")).sort();
const faults = [];
let count = 0;
for (const name of files) {
  const file = load("cases", name);
  if (!valid(file)) {
    for (const e of valid.errors) faults.push(`${name}${e.instancePath}: ${e.message}`);
    continue;
  }
  const actions = (file.catalogue ?? []).map((a) => a.name);
  if (new Set(actions).size !== actions.length) faults.push(`${name}: two actions share a name`);
  const seen = new Set();
  for (const c of file.cases) {
    count++;
    if (seen.has(c.name)) faults.push(`${name}: two cases are named "${c.name}"`);
    seen.add(c.name);
    if (file.kind === "decide" && c.problem) {
      const { reason } = c.decision.context;
      const type = `https://shutthegoatup.com/mayi/problems/${reason}`;
      if (c.problem.type !== type || !isDeepStrictEqual(c.problem[reason], c.decision.context[reason])) {
        faults.push(`${name}: "${c.name}": the problem and the decision disagree`);
      }
    }
    if (Array.isArray(c.expect) && c.expect.length !== c.checks) {
      faults.push(`${name}: "${c.name}": expects ${c.expect.length} conclusions for ${c.checks} checks`);
    }
  }
}
if (count === 0) faults.push("no cases found");

if (faults.length > 0) {
  console.error(faults.join("\n"));
  process.exit(1);
}
console.log(`${count} cases in ${files.length} files are valid`);
