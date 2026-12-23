export function size(bytes?: number) {
  if (bytes === undefined) return 'Unavailable'
  if (bytes === 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const exponent = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return (bytes / 1024 ** exponent).toLocaleString(undefined, { maximumFractionDigits: 1 }) + ' ' + units[exponent]
}
