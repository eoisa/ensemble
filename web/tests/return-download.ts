import { expect, type Locator, type Page } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import type { Receipt } from '../src/recall'

export async function inspectExport(page: Page, panel: Locator, mid: string) {
  const button = panel.getByRole('button', { name: 'Download receipt' })
  const refresh = panel.getByRole('button', { name: 'Refresh receipt' })
  const files: string[] = []
  page.on('download', (d) => files.push(d.suggestedFilename()))

  async function save(): Promise<Receipt> {
    const [download] = await Promise.all([page.waitForEvent('download'), button.click()])
    expect(download.suggestedFilename()).toBe('returns-' + mid + '-2.json')
    return JSON.parse(await readFile(await download.path(), 'utf8'))
  }

  // First collect and compare an actual service receipt.
  const real = await save()
  expect(real).toEqual(
    await (await page.request.get('/v1/missions/' + mid + '/recall?generation=2')).json(),
  )
  expect(real.work.items).toHaveLength(1)

  // Simulate several pages using this same response envelope. Force
  // a stale record, cancelled request and revoked grant at page two.
  const pattern = '**/recall?generation=2*'
  const first = real.work.items[0]
  const all = Array.from({ length: 1025 }, (_, i) => ({
    ...first,
    task: 'job_' + i,
    attempt: 'attempt_' + i,
  }))
  let trial = 'complete'
  let release: () => void = () => {}
  let calls = 0
  await page.route(pattern, async (route) => {
    const params = new URL(route.request().url()).searchParams
    const exportMode = params.get('export') === 'returns'
    const after = params.get('after')
    const second = after === 'attempt_1023'
    if (after && !second) return route.fulfill({ status: 404, body: '{}' })
    const rows = second ? all.slice(1024) : all.slice(0, exportMode ? 1024 : 64)
    const result = {
      ...real,
      assigned: all.length,
      returned: all.length,
      work: {
        revision: real.revision,
        items: rows,
        next: second ? undefined : rows.at(-1)?.attempt,
      },
    }
    if (second) {
      calls++
      if (trial === 'cancel')
        await new Promise<void>((resolve) => {
          release = resolve
        })
      if (trial === 'denied') return route.fulfill({ status: 403, body: '{}' })
      if (trial === 'changed') result.unknownBills++
      if (trial === 'repeated') result.work.items = [all[0]]
    }
    await route.fulfill({ json: result })
  })
  await refresh.click()
  await expect(panel).toContainText('1,025 / 1,025')
  expect((await save()).work.items).toEqual(all)
  expect(calls).toBe(1)
  trial = 'cancel'
  await button.click()
  await expect.poll(() => calls).toBe(2)
  await expect(panel).toContainText('Checked 1,024 of 1,025')
  await panel.getByRole('button', { name: 'Cancel download' }).click()
  release()
  await expect(button).toBeEnabled()
  for (const reason of ['denied', 'changed', 'repeated']) {
    trial = reason
    await button.click()
    await expect(panel).toContainText('No file was saved')
    await expect(panel).not.toContainText('No unresolved charges')
    await panel.getByRole('button', { name: 'Reload receipt' }).click()
    await expect(panel).toContainText('1,025 / 1,025')
  }
  expect(files).toHaveLength(2)
  expect(calls).toBe(5)
  await page.unroute(pattern)
  await refresh.click()
  await expect(panel).toContainText('1 / 1')
}
