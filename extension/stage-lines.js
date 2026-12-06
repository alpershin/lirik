globalThis.lirikLines = {
  lineAt(lines, pos) {
    let lo = 0
    let hi = lines.length - 1
    let found = -1
    while (lo <= hi) {
      const mid = (lo + hi) >> 1
      if (lines[mid].at <= pos) {
        found = mid
        lo = mid + 1
      } else hi = mid - 1
    }
    return found
  },
}
