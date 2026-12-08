import { test, expect } from './fixtures'

// Grafana fills in a panel display name from the field labels the backend
// returns. Both panels query with MetadataAsLabels, so the plugin's metadata
// labels are on the field.
test.describe('panel display name', () => {
  test('fills in a metadata label', async ({ readProvisionedDashboard, gotoDashboardPage }) => {
    const dashboard = await readProvisionedDashboard({ fileName: 'displaynames.json' })
    const dashboardPage = await gotoDashboardPage(dashboard)

    const panel = dashboardPage.getPanelByTitle('Measurement label')
    await expect(panel.getErrorIcon()).toBeHidden()
    await expect(panel.locator).toContainText('Speed of e2e.motor.speed')
  })

  test('fills in the QueryName and Aggregation labels', async ({ readProvisionedDashboard, gotoDashboardPage }) => {
    const dashboard = await readProvisionedDashboard({ fileName: 'displaynames.json' })
    const dashboardPage = await gotoDashboardPage(dashboard)

    const panel = dashboardPage.getPanelByTitle('Query name and aggregation labels')
    await expect(panel.getErrorIcon()).toBeHidden()
    await expect(panel.locator).toContainText('Line speed (mean)')
  })
})
