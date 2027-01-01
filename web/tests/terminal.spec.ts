import { test, expect } from '@playwright/test'
import { spawn } from 'node:child_process'
import { resolve } from 'node:path'

for (const control of [false, true]) {
  test(
    'pair the CLI and end ' +
      (control ? 'control access in the browser' : 'read access from the CLI'),
    async ({ page, baseURL }) => {
      const errors: string[] = []
      page.on('pageerror', (e) => errors.push(e.message))
      if (control) await page.setViewportSize({ width: 390, height: 844 })
      const options = await (await page.request.get('/auth/options')).json()
      const actor = options.accounts[0]
      expect(actor.user).toBe('alex')
      const proc = spawn(
        resolve('../.local/bin/terminal.test'),
        ['-test.run=^TestBrowserTerminal$', '-test.v'],
        {
          env: {
            PATH: process.env.PATH,
            HOME: process.env.HOME,
            ENSEMBLE_TEST_LOGIN: 'yes',
            ENSEMBLE_TEST_CONTROL: control ? 'yes' : 'no',
            ENSEMBLE_PROFILE: actor.tenant + '/' + actor.user,
            ENSEMBLE_SPACE: actor.space,
            ENSEMBLE_ORIGIN: baseURL,
          },
          stdio: ['ignore', 'pipe', 'pipe'],
        },
      )
      let log = ''
      proc.stdout.on('data', (data) => (log += data.toString()))
      proc.stderr.on('data', (data) => (log += data.toString()))
      const ended = new Promise<number | null>((resolve, reject) => {
        proc.once('exit', resolve)
        proc.once('error', reject)
      })
      try {
        await expect.poll(() => log.includes('/#terminal/')).toBeTruthy()
        const target = log.split('\n').find((line) => line.startsWith(baseURL + '/#terminal/'))!
        const match = /Match ([0-9A-F]{8})/.exec(log)?.[1]!
        expect(match).toHaveLength(8)
        await page.goto(target)
        await page.getByRole('button', { name: 'Continue' }).click()
        await expect(page.getByRole('heading', { name: 'Connect your terminal' })).toBeVisible()
        await expect(
          page.getByRole('heading', { name: control ? 'Read and control' : 'Read only' }),
        ).toBeVisible()
        await expect(page.getByText(/inspect reported posts and trace their use/)).toBeVisible()
        const field = page.getByLabel('Code from your terminal')
        const approve = page.getByRole('button', { name: 'Allow terminal access' })
        await expect(approve).toBeDisabled()
        await field.fill(match === 'BADCAFE0' ? 'BADCAFE1' : 'BADCAFE0')
        await approve.click()
        await expect(page.getByRole('alert')).toContainText('Check that the code')
        expect(
          await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
        ).toBeTruthy()
        await field.fill(match.toLowerCase())
        await approve.click()
        await page.getByText('Approval received.', { exact: false }).waitFor()
        // Report the failed stage without including a login URL or credentials.
        await expect
          .poll(() => {
            if (log.includes('Terminal authenticated through the API')) return 'ready'
            const failed = /inspection failed (incidents|review-access) (transport|\d{3})/.exec(log)
            if (failed) return failed[0]
            for (const stage of [
              'bad identity',
              'missing inspection page',
              'invalid inspection path',
              'unable to read own history',
              'mission outside filter',
            ]) {
              if (log.includes(stage)) return stage
            }
            return proc.exitCode === null ? 'linking' : 'client exited before verification'
          })
          .toBe('ready')
        if (control) {
          await page.goto('/#workspace')
          const grants = page.getByRole('region', { name: 'Your terminals' })
          await expect(grants).toContainText('Read and control')
          await grants.getByText('Connection settings').click()
          await expect(grants).toContainText('ENSEMBLE_PROFILE=' + actor.tenant + '/' + actor.user)
          expect(
            await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
          ).toBeTruthy()
          await grants.getByRole('button', { name: 'Revoke terminal' }).click()
          await expect(grants.getByRole('button', { name: 'Revoke terminal' })).toHaveCount(0)
        }
        expect(await ended).toBe(0)
        expect(log).toContain('Access ended')
        expect(log).not.toContain('ensemble-cli-v1/')
        expect(await (await page.request.get('/v1/terminals')).json()).toEqual([])
        expect(errors).toEqual([])
      } finally {
        if (proc.exitCode === null) proc.kill()
      }
    },
  )
}
