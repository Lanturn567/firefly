const {
  test,
  expect
} = require('@playwright/test');
const alice = '00000000-0000-0000-0000-000000000001',
  bob = '00000000-0000-0000-0000-000000000002',
  carol = '00000000-0000-0000-0000-000000000003',
  outsider = '00000000-0000-0000-0000-000000000004';
test('dinner, repayments, permissions and explicit refresh', async ({
  page,
  request
}) => {
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  await page.goto('/');
  await expect(page.getByRole('heading', {
    name: /Keep the memories/
  })).toBeVisible();
  await page.getByRole('link', {
    name: /Open local dashboard/
  }).click();
  await page.locator('#actor').selectOption(alice);
  await page.locator('#create-group input').fill('Firefly browser dinner');
  await page.locator('#create-group button').click();
  await expect(page.locator('#notice')).toContainText('Saved.');
  await page.locator('#refresh').click();
  await expect(page.locator('#group-name')).toHaveText('Firefly browser dinner');
  for (const u of [bob, carol]) {
    await page.locator('#add-user').selectOption(u);
    await page.locator('#add-member button').click();
    await expect(page.locator('#notice')).toContainText('Saved.');
    await page.locator('#refresh').click();
    await expect(page.locator('#notice')).toBeHidden();
  }
  await page.locator('#new-expense').click();
  const f = page.locator('#expense-form');
  await f.locator('[name=description]').fill('Dinner with friends');
  await f.locator('[name=amount]').fill('120.00');
  await page.locator('#payer-rows input').fill('90');
  await page.locator('#add-payer').click();
  await page.locator('#payer-rows select').nth(1).selectOption(bob);
  await page.locator('#payer-rows input').nth(1).fill('30');
  await f.getByRole('button', {
    name: 'Save expense'
  }).click();
  await expect(page.locator('#expense-dialog')).not.toBeVisible();
  await expect(page.locator('#expenses')).not.toContainText('Dinner with friends');
  await page.locator('#refresh').click();
  await expect(page.locator('#balances')).toContainText('$50.00');
  await expect(page.locator('#balances')).toContainText('-$10.00');
  await expect(page.locator('#balances')).toContainText('-$40.00');
  for (const [u, amount] of [
      [bob, '10'],
      [carol, '40']
    ]) {
    await page.locator('#new-settlement').click();
    const sf = page.locator('#settlement-form');
    await sf.locator('[name=from_user_id]').selectOption(u);
    await sf.locator('[name=to_user_id]').selectOption(alice);
    await sf.locator('[name=amount]').fill(amount);
    await sf.getByRole('button', {
      name: 'Save repayment'
    }).click();
    await expect(page.locator('#settlement-dialog')).not.toBeVisible();
    await page.locator('#refresh').click();
    await expect(page.locator('#notice')).toBeHidden();
  }
  await expect(page.locator('#balances strong')).toHaveText(['$0.00', '$0.00', '$0.00']);
  const groups = await (await request.get('/api/v1/groups', {
    headers: {
      'X-Dev-User-ID': alice
    }
  })).json();
  const group = groups.data.find(g => g.name === 'Firefly browser dinner');
  const response = await request.post('/api/v1/groups/' + group.id + '/expenses', {
    headers: {
      'X-Dev-User-ID': alice
    },
    data: {
      description: 'Created in another client',
      amount_minor: 100,
      occurred_at: '2026-12-10T12:00:00Z',
      payers: [{
        user_id: alice,
        amount_minor: 100
      }],
      shares: [{
        user_id: alice,
        amount_minor: 100
      }]
    }
  });
  expect(response.status()).toBe(201);
  await expect(page.locator('#expenses')).not.toContainText('Created in another client');
  await page.locator('#refresh').click();
  await expect(page.locator('#expenses')).toContainText('Created in another client');
  await page.locator('#actor').selectOption(outsider);
  await expect(page.locator('#group-view')).toBeHidden();
  await expect(page.locator('#group-list')).not.toContainText('Firefly browser dinner');
  expect(errors).toEqual([]);
});
