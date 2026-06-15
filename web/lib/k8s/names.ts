// jobName builds a unique, DNS-1123-compliant Job name with a kind prefix and a
// short random suffix. Job names must be <=63 chars, lowercase alphanumerics and
// '-'. We keep the prefix short and append a base36 random suffix.
export function jobName(prefix: string): string {
  const suffix = randomSuffix(8);
  return `${prefix}-${suffix}`;
}

function randomSuffix(len: number): string {
  // crypto.getRandomValues is available in the Node/Next runtime.
  const bytes = new Uint8Array(len);
  crypto.getRandomValues(bytes);
  let out = "";
  const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789";
  for (const b of bytes) out += alphabet[b % alphabet.length];
  return out;
}
