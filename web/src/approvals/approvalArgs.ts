export interface ArgPair {
  readonly name: string;
  readonly value: string;
}

/**
 * The gateway card's arguments as name and value pairs, read as parseGatewayArgs does
 * (internal/approvaltext/presentation_gateway.go): a line at the margin opens an argument, one
 * indented by two spaces continues the value before it, so a value never reads as an argument.
 */
export function argPairs(args: string): readonly ArgPair[] {
  const pairs: { name: string; value: string }[] = [];
  for (const line of args.split('\n')) {
    const last = pairs.at(-1);
    if (last !== undefined && line.startsWith('  ')) {
      last.value += `\n${line.slice(2)}`;
      continue;
    }
    const end = line.indexOf(': ');
    pairs.push(
      end < 0
        ? { name: '', value: line }
        : { name: line.slice(0, end), value: line.slice(end + 2) },
    );
  }
  return pairs;
}

/** The pairs as the card's own text, which argPairs reads back. */
export function argsText(pairs: readonly ArgPair[]): string {
  return pairs
    .map(({ name, value }) => (name === '' ? '' : `${name}: `) + value.replaceAll('\n', '\n  '))
    .join('\n');
}
