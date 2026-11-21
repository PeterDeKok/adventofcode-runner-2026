// Answers the fake server's invented puzzle: node solve.ts DAY PART INPUT
import { readFileSync } from "node:fs";

const [day, part, input] = process.argv.slice(2);
const data: string = readFileSync(input, "utf8");
const start = process.hrtime.bigint();
let sum: number = 0;
for (const f of data.split(/\s+/)) {
  if (f !== "") sum += Number(f);
}
if (part === "2") sum *= Number(day);
process.stderr.write(`{"aoc_timing_ns": ${process.hrtime.bigint() - start}}\n`);
console.log(sum);
