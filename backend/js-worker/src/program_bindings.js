import { op_program_tool, op_program_tool_names } from "ext:core/ops";

const names = op_program_tool_names();
if (names) {
  const { stringify, parse } = JSON;
  const tools = Object.create(null);
  for (const name of names) {
    tools[name] = async (args = {}) => parse(await op_program_tool(name, stringify(args)));
  }
  Object.defineProperty(globalThis, "tools", { value: Object.freeze(tools) });
}
