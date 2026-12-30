/** Whether what a prune can free is worth a warning: a quarter of the disk or more. */
export function buildCacheIsLarge(prunableBytes: number, diskTotalGb: number) {
  return diskTotalGb > 0 && prunableBytes >= (diskTotalGb * 1024 ** 3) / 4
}
