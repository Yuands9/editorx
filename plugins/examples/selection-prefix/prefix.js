function run(input) {
  const prefix = input.settings.prefix;
  return input.selection.split(/\r?\n/).map(line => line ? prefix + line : line).join("\n");
}
