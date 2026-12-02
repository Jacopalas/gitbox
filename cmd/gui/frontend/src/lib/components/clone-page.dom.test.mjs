import assert from 'node:assert/strict'
import { test } from 'node:test'
import { mount } from '../testing/mount.mjs'

// The clone page (#547): activating a clone opens its page with the tabs
// Changes, History and Git configuration; Back and Esc return to the list
// with its scroll position and the clone's row focused; every action the
// row offers stays on the page; and the temporary layout switch shows the
// same open clone as a full page, beside the list, or below its row. The
// accounts, clones and tools are fixtures: no host, no token.
const source = 'fixture'
const account = 'demo'
const target = 'example/target'
const other = 'example/other'
const targetKey = `${source}/${target}`
const otherKey = `${source}/${other}`

function status(repo, state, extra = {}) {
  return {
    source, repo, state, account, path: `/fixture/${repo}`, ahead: 0,
    behind: state === 'behind' ? 2 : 0, modified: state === 'dirty' ? 1 : 0, untracked: 0, conflicts: 0, ...extra,
  }
}

async function dashboard(t) {
  const ui = await mount(t)
  const { App, render, fakeBridge, waitFor, window } = ui
  // The target is behind, so it offers Pull; Gitbox could not repair its
  // settings (Reconcile below), so it offers Retry repair.
  const rows = [status(target, 'behind'), status(other, 'dirty')]
  const detail = (repo) => ({ branch: `${repo.split('/')[1]}-branch`, ahead: 0, behind: 2, changed: [], untracked: [], incoming: [] })
  const native = fakeBridge(window, {
    MarkStartup: async () => {},
    GetWindowMode: async () => 'main',
    CheckUpdateRecovery: async () => '',
    GetConfigLoadError: async () => '',
    IsFirstRun: async () => false,
    GetStartupSnapshot: async () => ({
      eventWatermark: 10,
      config: {
        version: 5, revision: 1,
        global: {
          roots: ['/fixture'], language: 'en', collapsed: { view: 'all' },
          editors: [{ name: 'Fixture Editor', command: 'fixture-editor' }],
          terminal_profiles: [{ id: 'fixture-term', name: 'Fixture Terminal', terminal: 'Terminal', shell: 'zsh', default: true }],
          ai_harnesses: [{ name: 'Fixture Harness', command: 'fixture-harness', source: 'detected' }],
        },
        accounts: { [account]: {
          provider: 'github', url: 'https://example.invalid', username: account,
          name: 'Demo User', email: 'demo@example.invalid', default_credential_type: 'token',
        } },
        sources: { [source]: { account, repos: { [target]: {}, [other]: {} }, repoOrder: [target, other] } },
      },
      nesting: {}, credentialFindings: [], configPath: '/fixture/config.json',
      appVersion: 'test', os: 'darwin', serverOS: 'darwin',
    }),
    BeginStatus: async () => {},
    RunTask: async () => 'finished',
    CheckGlobalIdentity: async () => ({ hasName: false, hasEmail: false }),
    IsGlobalGCMConfigNeeded: async () => false,
    GetCheckGlobalGitignore: async () => false,
    GetAutostart: async () => false,
    GetPRSettings: async () => ({ enabled: true, includeDrafts: false }),
    Reconcile: async () => ({ adopted: 0, relinked: 0, repairs: [{ source, repo: target, warnings: ['fixture repair warning'] }] }),
    RepoNesting: async () => ({}),
    SetCollapsed: async () => {},
    ListRemotes: async () => ({ remotes: [], remoteEditors: [] }),
    GetAllStatus: async () => rows,
    GetRepoDetail: async (_source, repo) => detail(repo),
    GetIdentityProof: async () => ({ git: {} }),
    CredentialVerify: async () => ({ primary: 'ok', pat: 'none', status: 'ok' }),
    FetchRepo: async () => {},
    PullRepo: async () => {},
    CheckGitHubCLIAccount: async () => ({ mismatch: false }),
  })
  render(App)
  const begun = () => native.calls.find((c) => c.name === 'BeginStatus')
  await waitFor(() => assert.ok(begun()))
  native.emit('status:batch', { schema: 1, sequence: 11, operationID: '7', configRevision: 1, payload: { passID: begun().args[0], revision: 1, items: rows, done: true } })
  native.emit('pr:refreshed', { schema: 1, sequence: 12, operationID: '8', configRevision: 1, payload: { accountKey: account, byRepo: { [target]: {
    authored: [{ number: 7, title: 'Fixture change', url: 'https://example.invalid/pr/7', author: account, updated: '', isDraft: false, repoFull: target }],
    reviewRequested: [],
  } } } })
  await waitFor(() => assert.ok(native.calls.some((c) => c.name === 'Reconcile')))
  const doc = window.document
  const row = (key) => [...doc.querySelectorAll('.list-pane .repo-row')].find((el) => el.dataset.repoKey === key)
  await waitFor(() => {
    assert.ok(row(targetKey)?.querySelector('.pr-badge'))
    assert.ok(row(targetKey).nextElementSibling?.classList.contains('repair-warning'))
  })
  const page = () => doc.querySelector('section.clone-page')
  const listPane = () => doc.querySelector('.list-pane')
  const scroller = () => doc.querySelector('.list-pane .view-scroll')
  return { ...ui, native, doc, row, page, listPane, scroller }
}

// The names of the buttons a person can reach in an element.
const buttonNames = (el) => [...el.querySelectorAll('button')].map((b) => (b.getAttribute('aria-label') || b.textContent).trim())

// The menu items of a ⋯ menu, opened from the given Actions button and closed again.
async function menuItems(ui, actions) {
  await ui.fireEvent.click(actions)
  const menu = await ui.waitFor(() => {
    const found = actions.closest('.action-menu-container').querySelector('[role="menu"]')
    assert.ok(found)
    return found
  })
  const items = [...menu.querySelectorAll('[role="menuitem"]')].map((b) => b.textContent.replace(/\s+/g, ' ').trim())
  await ui.fireEvent.click(actions)
  await ui.waitFor(() => assert.equal(actions.closest('.action-menu-container').querySelector('[role="menu"]'), null))
  return items
}

test('activating a clone opens its page; Back and Esc return to the list where it was', async (t) => {
  const ui = await dashboard(t)
  const { fireEvent, waitFor, within, doc, row, page, listPane, scroller, native } = ui
  const list = scroller()
  list.scrollTop = 240

  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(page()))
  assert.equal(page().getAttribute('aria-label'), `Clone ${target}`)
  // The page covers the list, which stays where it was and out of reach.
  assert.equal(listPane().inert, true)
  const tabs = within(page())
  for (const name of ['Changes', 'History', 'Git configuration']) assert.ok(tabs.getByRole('button', { name }), name)
  // The header names the clone and its status; Changes shows its details.
  assert.ok(within(page().querySelector('header')).getByText(target))
  assert.ok(within(page().querySelector('header')).getByText(/Behind/i))
  await waitFor(() => assert.ok(tabs.getByText('target-branch')))
  assert.deepEqual(native.calls.filter((c) => c.name === 'GetRepoDetail').map((c) => c.args), [[source, target]])
  // History waits for its own task.
  await fireEvent.click(tabs.getByRole('button', { name: 'History' }))
  assert.ok(tabs.getByText('The history of this clone will appear here.'))
  // The page takes the focus to Back.
  assert.equal(doc.activeElement, tabs.getByRole('button', { name: 'Back to the list' }))

  await fireEvent.click(tabs.getByRole('button', { name: 'Back to the list' }))
  await waitFor(() => assert.equal(page(), null))
  assert.equal(scroller(), list, 'the list was never rebuilt')
  assert.equal(list.scrollTop, 240)
  assert.ok(!listPane().inert)
  assert.equal(doc.activeElement, row(targetKey))

  // Esc does the same, from anywhere on the page.
  await fireEvent.click(row(otherKey))
  await waitFor(() => assert.ok(page()))
  await fireEvent.keyDown(doc.activeElement, { key: 'Escape' })
  await waitFor(() => assert.equal(page(), null))
  assert.equal(scroller().scrollTop, 240)
  assert.equal(doc.activeElement, row(otherKey))
})

test('every action of the clone row is reachable on its page', async (t) => {
  const ui = await dashboard(t)
  const { fireEvent, waitFor, within, row, page, native, doc } = ui
  // What the row offered before the page existed (#547): the three
  // launchers, the PR list, Pull, Fetch, the ⋯ menu with its open, open
  // with, maintenance and removal entries, and Retry repair.
  const checklist = ['Open with Fixture Harness', 'Open with Fixture Editor', 'Open with Fixture Terminal', '📝 1', 'Pull FF only', 'Fetch', 'Actions', 'Retry repair']
  const menuChecklist = ['Navigate to repo', 'Reveal in Finder', 'Fixture Harness', 'Fixture Editor', 'Fixture Terminal', 'Sweep branches', 'Mark as multi-repo container', 'Stop showing this project', 'Delete clone folder…']
  const rowArea = (el) => {
    const box = doc.createElement('div')
    box.append(el.cloneNode(true))
    if (el.nextElementSibling?.classList.contains('repair-warning')) box.append(el.nextElementSibling.cloneNode(true))
    return box
  }
  const inList = buttonNames(rowArea(row(targetKey)))
  const listMenu = await menuItems(ui, within(row(targetKey)).getByRole('button', { name: 'Actions' }))
  for (const name of checklist) assert.ok(inList.some((n) => n.replace(/\s+/g, ' ') === name), `the list row offers ${name}: ${inList}`)
  for (const name of menuChecklist) assert.ok(listMenu.some((n) => n.includes(name)), `the list menu offers ${name}: ${listMenu}`)

  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(page()))
  const onPage = buttonNames(page())
  for (const name of inList) assert.ok(onPage.includes(name), `the page offers ${name}`)
  const header = within(page().querySelector('header'))
  assert.deepEqual(await menuItems(ui, header.getByRole('button', { name: 'Actions' })), listMenu)
  // The page's menu opens on the page alone.
  await fireEvent.click(header.getByRole('button', { name: 'Actions' }))
  assert.equal(doc.querySelectorAll('[role="menu"]').length, 1)
  await fireEvent.click(header.getByRole('button', { name: 'Actions' }))

  // The actions act on the clone.
  await fireEvent.click(header.getByRole('button', { name: 'Fetch' }))
  await fireEvent.click(within(page()).getByRole('button', { name: 'Retry repair' }))
  // A pull keeps the page open, with its progress in the header.
  await fireEvent.click(header.getByRole('button', { name: /^Pull/ }))
  await waitFor(() => assert.ok(page().querySelector('header .progress-track')))
  await waitFor(() => {
    assert.deepEqual(native.calls.filter((c) => c.name === 'FetchRepo').map((c) => c.args), [[source, target], [source, target]])
    assert.deepEqual(native.calls.filter((c) => c.name === 'PullRepo').map((c) => c.args), [[source, target]])
  })
})

test('the temporary switch shows the open clone as a full page, beside the list or below its row', async (t) => {
  const ui = await dashboard(t)
  const { fireEvent, waitFor, within, screen, doc, row, page, listPane, window } = ui
  const choose = async (label) => {
    await fireEvent.click(screen.getByTitle('Preferences'))
    const group = await waitFor(() => doc.querySelector('[data-option="cloneLayout"]'))
    assert.match(group.textContent, /Clone layout \(temporary\)/)
    await fireEvent.click(within(group).getByRole('button', { name: label }))
    assert.equal(within(group).getByRole('button', { name: label }).getAttribute('aria-pressed'), 'true')
    await fireEvent.click(screen.getByRole('button', { name: /Back$/ }))
    await waitFor(() => assert.ok(row(targetKey)))
  }

  // Full page is the default.
  const group = async () => {
    await fireEvent.click(screen.getByTitle('Preferences'))
    return waitFor(() => doc.querySelector('[data-option="cloneLayout"]'))
  }
  assert.equal(within(await group()).getByRole('button', { name: 'Full page' }).getAttribute('aria-pressed'), 'true')
  await fireEvent.click(screen.getByRole('button', { name: /Back$/ }))
  await waitFor(() => assert.ok(row(targetKey)))

  // Split: the page sits beside the list, which stays usable and marks the open clone.
  await choose('Split')
  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(page()))
  assert.ok(doc.querySelector('.clone-area.split'))
  assert.ok(!listPane().inert)
  assert.equal(row(targetKey).getAttribute('aria-current'), 'true')
  // Another row opens its own clone in the same place.
  await fireEvent.click(row(otherKey))
  await waitFor(() => assert.equal(page().getAttribute('aria-label'), `Clone ${other}`))
  assert.equal(row(targetKey).getAttribute('aria-current'), null)
  await fireEvent.click(within(page()).getByRole('button', { name: 'Back to the list' }))
  await waitFor(() => assert.equal(page(), null))
  assert.equal(doc.activeElement, row(otherKey))

  // Inline: the tabs follow the row, and Open as page expands them into the full page.
  await choose('Inline')
  await fireEvent.click(row(targetKey))
  const panel = await waitFor(() => {
    const found = row(targetKey).parentElement.querySelector('.repo-detail')
    assert.ok(found)
    return found
  })
  assert.equal(page(), null)
  for (const name of ['Changes', 'History', 'Git configuration']) assert.ok(within(panel).getByRole('button', { name }), name)
  await fireEvent.click(within(panel).getByRole('button', { name: /Open as page/ }))
  await waitFor(() => assert.ok(page()))
  assert.equal(listPane().inert, true)
  await fireEvent.keyDown(doc.activeElement, { key: 'Escape' })
  await waitFor(() => assert.equal(page(), null))
  assert.equal(doc.querySelector('.repo-detail'), null, 'Esc closes the clone, not only the page')
  assert.equal(doc.activeElement, row(targetKey))

  // The choice is kept for the next start.
  assert.equal(window.localStorage.getItem('gitbox.temporary.cloneLayout'), 'inline')
})
