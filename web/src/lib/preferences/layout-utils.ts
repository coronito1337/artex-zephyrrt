/** A retired or missing preference must not leave the DOM and the store with different values. */
export function readPreferenceAttribute<T extends string>(
  root: Pick<Element, "getAttribute" | "setAttribute">,
  name: string,
  allowed: readonly T[],
  fallback: T,
): T {
  const raw = root.getAttribute(name);
  const value = allowed.find((option) => option === raw);
  if (value !== undefined) return value;
  root.setAttribute(name, fallback);
  return fallback;
}
