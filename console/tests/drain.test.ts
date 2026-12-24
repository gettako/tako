import { describe, expect, mock, test } from "bun:test"

import { ApiError } from "@/lib/api"
import { DEPLOYMENTS_IN_PROGRESS, withDeployDrain } from "@/lib/drain"

const refusal = () =>
  new ApiError("1 deployment(s) still running.", 409, DEPLOYMENTS_IN_PROGRESS)

describe("withDeployDrain", () => {
  test("runs once when nothing is deploying", async () => {
    const run = mock(async () => "ok")
    expect(await withDeployDrain(run)).toBe("ok")
    expect(run).toHaveBeenCalledTimes(1)
    expect(run).toHaveBeenCalledWith(false)
  })

  test("repeats with force after the operator confirms", async () => {
    const confirm = mock(async () => true)
    const run = mock(async (force: boolean) => {
      if (!force) throw refusal()
      return "forced"
    })
    expect(await withDeployDrain(run, confirm)).toBe("forced")
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(run).toHaveBeenLastCalledWith(true)
  })

  test("rethrows the refusal when the operator declines", async () => {
    const confirm = mock(async () => false)
    const run = mock(async () => {
      throw refusal()
    })
    await expect(withDeployDrain(run, confirm)).rejects.toBeInstanceOf(ApiError)
    expect(run).toHaveBeenCalledTimes(1)
  })

  test("does not intercept other errors", async () => {
    const confirm = mock(async () => true)
    const run = mock(async () => {
      throw new ApiError("boom", 500)
    })
    await expect(withDeployDrain(run, confirm)).rejects.toThrow("boom")
    expect(confirm).not.toHaveBeenCalled()
  })
})
