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

// The history of the target (#548), newest first: two incoming commits on
// origin/main, then main, where HEAD is, and its first version. Older
// history waits behind the cursor.
const hash = (n) => n.repeat(40).slice(0, 40)
const historyRows = [
  { hash: hash('e'), parents: [hash('d')], author: 'Ana', time: 1700000400, subject: 'Incoming two', lane: 0, edges: [{ from: 0, to: 0, kind: 'out', incoming: true }], incoming: true },
  { hash: hash('d'), parents: [hash('c')], author: 'Ana', time: 1700000300, subject: 'Incoming one', lane: 0, edges: [{ from: 0, to: 0, kind: 'in', incoming: true }, { from: 0, to: 0, kind: 'out', incoming: true }], incoming: true },
  { hash: hash('c'), parents: [hash('b')], author: 'Bo', time: 1700000200, subject: 'Main work', lane: 0, edges: [{ from: 0, to: 0, kind: 'in' }, { from: 0, to: 0, kind: 'out', main: true }], main: true },
  { hash: hash('b'), parents: [], author: 'Bo', time: 1700000100, subject: 'First version', lane: 0, edges: [{ from: 0, to: 0, kind: 'in', main: true }], main: true },
]
const historyPage = {
  rows: historyRows, head: 'main', headHash: hash('c'), upstream: 'origin/main', upstreamHash: hash('e'), next: 'cursor-1',
  branches: [{ name: 'main', remote: false, hash: hash('c') }, { name: 'origin/main', remote: true, hash: hash('e') }],
}
const olderPage = { rows: [{ hash: hash('a'), parents: [], author: 'Bo', time: 1600000000, subject: 'Older work', lane: 0, edges: [] }] }

async function dashboard(t, { history = async (_s, _r, cursor) => (cursor ? olderPage : historyPage), reducedMotion = false, responses = {}, rows: given } = {}) {
  const ui = await mount(t)
  const { App, render, fakeBridge, waitFor, window } = ui
  if (reducedMotion) {
    const media = window.matchMedia
    window.matchMedia = (query) => Object.assign(media(query), { matches: query.includes('reduced-motion') })
  }
  // The target is behind, so it offers Pull; Gitbox could not repair its
  // settings (Reconcile below), so it offers Retry repair.
  const rows = given ?? [status(target, 'behind'), status(other, 'dirty')]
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
    GetRepoHistory: history,
    GetIdentityProof: async () => ({ git: {} }),
    CredentialVerify: async () => ({ primary: 'ok', pat: 'none', status: 'ok' }),
    FetchRepo: async () => {},
    PullRepo: async () => {},
    CheckGitHubCLIAccount: async () => ({ mismatch: false }),
    ...responses,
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
  // History reads the clone's graph.
  await fireEvent.click(tabs.getByRole('button', { name: 'History' }))
  await waitFor(() => assert.ok(tabs.getByText('Main work')))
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

test('the History tab draws the clone\'s graph, its marks and its next step, and loads older history (#548)', async (t) => {
  const ui = await dashboard(t)
  const { fireEvent, waitFor, within, row, page, native, window } = ui
  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(page()))
  const tabs = within(page())
  await fireEvent.click(tabs.getByRole('button', { name: 'History' }))
  await waitFor(() => assert.ok(tabs.getByText('Main work')))
  const reads = () => native.calls.filter((c) => c.name === 'GetRepoHistory').map((c) => c.args)
  assert.deepEqual(reads(), [[source, target, '']])

  const rowOf = (subject) => tabs.getByText(subject).closest('.history-row')
  // HEAD's commit: You are here, in the accent colour with its halo, on main.
  const here = within(rowOf('Main work'))
  assert.ok(here.getByText('You are here'))
  assert.ok(here.getByText('HEAD'))
  assert.ok(here.getByText('ccccccc'))
  assert.ok(here.getByText('main'))
  // You are here comes before the branch labels, so a long name never pushes it out of sight.
  const line = rowOf('Main work').querySelector('.history-line')
  assert.ok(line.querySelector('.tag.here').compareDocumentPosition(line.querySelector('.pill')) & Node.DOCUMENT_POSITION_FOLLOWING)
  assert.equal(line.querySelector('.pill').getAttribute('title'), 'main')
  assert.equal(page().querySelectorAll('.node.here').length, 1)
  assert.ok(rowOf('Main work').querySelector('.node.here') && rowOf('Main work').querySelector('.halo'))
  // The upstream's commit carries the cloud mark; the incoming commits are dashed ghosts.
  assert.ok(within(rowOf('Incoming two')).getByRole('img', { name: 'Your published copy reaches here' }))
  assert.ok(within(rowOf('Incoming two')).getByText('origin/main'))
  for (const subject of ['Incoming two', 'Incoming one']) {
    assert.ok(within(rowOf(subject)).getByText('Incoming'), subject)
    assert.ok(rowOf(subject).querySelector('.node.ghost'), subject)
    assert.ok(rowOf(subject).querySelector('path.edge.dashed'), subject)
  }
  assert.equal(rowOf('First version').querySelector('.node.ghost'), null)
  // The incoming colour is the clone list's Behind colour.
  const behind = row(targetKey).querySelector('.status-text').style.color
  assert.ok(behind)
  assert.equal(rowOf('Incoming one').querySelector('.node.ghost').style.stroke, behind)
  // The side panel names the next step.
  const panel = within(page().querySelector('.history-panel'))
  assert.ok(panel.getByText('Updates to bring in'))
  assert.ok(panel.getByText(/^2 new versions are waiting/))
  assert.ok(panel.getByText('behind'))

  // The Git terms toggle starts on; off, the terms and hashes go, and the choice is kept.
  const toggle = tabs.getByRole('switch', { name: 'Git terms' })
  assert.equal(toggle.checked, true)
  await fireEvent.click(toggle)
  await waitFor(() => assert.equal(here.queryByText('HEAD'), null))
  assert.equal(here.queryByText('ccccccc'), null)
  assert.equal(panel.queryByText('behind'), null)
  assert.ok(here.getByText('You are here'), 'the plain label stays')
  assert.equal(window.localStorage.getItem('gitbox.gitTerms'), 'off')
  await fireEvent.click(toggle)
  await waitFor(() => assert.ok(here.getByText('HEAD')))

  // Older history comes on request, from the page's cursor, until there is no more.
  await fireEvent.click(tabs.getByRole('button', { name: 'Load older history' }))
  await waitFor(() => assert.ok(tabs.getByText('Older work')))
  assert.deepEqual(reads(), [[source, target, ''], [source, target, 'cursor-1']])
  assert.equal(tabs.queryByRole('button', { name: 'Load older history' }), null)
  assert.ok(tabs.getByText('The history starts here.'), 'a fully loaded history says where it ends')
  assert.deepEqual(native.unexpected, [])
})

test('thousands of loaded commits draw only the rows on screen (#548)', async (t) => {
  const many = Array.from({ length: 3000 }, (_, i) => ({
    hash: String(i).padStart(40, '0'), parents: i < 2999 ? [String(i + 1).padStart(40, '0')] : [], author: 'Ana', time: 1700000000 - i,
    subject: `Commit ${i}`, lane: 0, edges: [...(i ? [{ from: 0, to: 0, kind: 'in' }] : []), ...(i < 2999 ? [{ from: 0, to: 0, kind: 'out' }] : [])],
  }))
  const ui = await dashboard(t, { history: async () => ({ rows: many, head: 'main', headHash: many[0].hash, branches: [] }) })
  const { fireEvent, waitFor, within, row, page } = ui
  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(page()))
  await fireEvent.click(within(page()).getByRole('button', { name: 'History' }))
  await waitFor(() => assert.ok(within(page()).getByText('Commit 0')))
  const list = page().querySelector('.history-list')
  assert.equal(page().querySelector('.history-space').style.height, `${3000 * 44}px`)
  assert.ok(page().querySelectorAll('.history-row').length < 50, `${page().querySelectorAll('.history-row').length} rows drawn`)

  list.scrollTop = 44 * 1500
  await fireEvent.scroll(list)
  await waitFor(() => assert.ok(within(page()).getByText('Commit 1500')))
  assert.equal(within(page()).queryByText('Commit 0'), null)
  const drawn = page().querySelectorAll('.history-row')
  assert.ok(drawn.length < 50)
  const at = [...drawn].find((el) => el.textContent.includes('Commit 1500'))
  assert.equal(at.style.transform, `translateY(${1500 * 44}px)`)
  assert.equal(at.getAttribute('aria-posinset'), '1501')
})

test('a dirty clone shows its unsaved changes above HEAD; reduced motion fades (#548)', async (t) => {
  const ui = await dashboard(t, { reducedMotion: true })
  const { fireEvent, waitFor, within, row, page } = ui
  await fireEvent.click(row(otherKey))
  await waitFor(() => assert.ok(page()))
  const tabs = within(page())
  await fireEvent.click(tabs.getByRole('button', { name: 'History' }))
  await waitFor(() => assert.ok(tabs.getByText('Main work')))
  const unsaved = page().querySelector('.history-row.unsaved-row')
  assert.ok(within(unsaved).getByText('Unsaved changes'))
  assert.ok(within(unsaved).getByText('working tree'))
  assert.ok(within(unsaved).getByText('1 file'))
  assert.ok(unsaved.querySelector('.node.unsaved'))
  const headRow = tabs.getByText('Main work').closest('.history-row')
  assert.equal(Number(unsaved.getAttribute('aria-posinset')) + 1, Number(headRow.getAttribute('aria-posinset')), 'the unsaved node sits right above HEAD')
  const panel = within(page().querySelector('.history-panel'))
  assert.ok(panel.getByText('Unsaved changes'))
  assert.ok(panel.getByText(/^1 file changed since the last saved version/))
  assert.ok(page().querySelector('.history.reduced'))
})

// The History menus (#549): the branches of the target, each with what the
// host's preflight says about switching to it.
const switchBranches = [
  { name: 'main', remote: false, hash: hash('c') },
  { name: 'origin/main', remote: true, hash: hash('e') },
  { name: 'feature', remote: false, hash: hash('b') },
  { name: 'linked', remote: false, hash: hash('b') },
  { name: 'origin/topic', remote: true, hash: hash('d') },
]
const switchAnswers = {
  main: { block: 'current', branch: 'main' },
  'origin/main': { block: 'localExists', branch: 'main' },
  feature: { block: 'dirty', branch: 'feature', changes: 3 },
  linked: { block: 'worktree', branch: 'linked', worktree: '/fixture/linked' },
  'origin/topic': { branch: 'topic' },
}

async function historyMenus(t, extra = {}) {
  let page = { ...historyPage, branches: switchBranches, next: '' }
  const ui = await dashboard(t, {
    history: async () => page,
    responses: {
      PreviewSwitch: async (_s, _r, branch) => switchAnswers[branch],
      SwitchBranch: async (_s, _r, branch) => (branch === 'origin/topic'
        ? { check: { branch: 'topic' }, previous: 'main', files: 2 }
        : { check: { branch }, previous: 'topic', files: 2 }),
      ...extra,
    },
  })
  const { fireEvent, waitFor, within, row, page: clonePage } = ui
  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(clonePage()))
  const tabs = within(clonePage())
  await fireEvent.click(tabs.getByRole('button', { name: 'History' }))
  await waitFor(() => assert.ok(tabs.getByText('Main work')))
  const doc = ui.window.document
  const pill = (name) => [...clonePage().querySelectorAll('button.pill')].find((b) => b.textContent.trim() === name)
  // The menu of a node: its entries as text, once no preflight is pending.
  const menuOf = async (target, how = 'contextMenu') => {
    await fireEvent[how](target)
    const menu = await waitFor(() => {
      const found = doc.querySelector('.history-menu[role="menu"]')
      assert.ok(found)
      assert.equal(found.textContent.includes('Checking…'), false)
      return found
    })
    return menu
  }
  const entries = (menu) => [...menu.querySelectorAll('[role="menuitem"]')].map((b) => ({
    text: b.textContent.replace(/\s+/g, ' ').trim(), locked: b.getAttribute('aria-disabled') === 'true',
  }))
  const closeMenu = async (menu) => {
    await fireEvent.keyDown(menu, { key: 'Escape' })
    await waitFor(() => assert.equal(doc.querySelector('.history-menu'), null))
  }
  return { ...ui, tabs, pill, menuOf, entries, closeMenu, setPage: (next) => { page = next } }
}

test('the History menus come from the action registry and say why a switch is locked (#549)', async (t) => {
  const ui = await historyMenus(t)
  const { native, pill, menuOf, entries, closeMenu, page, tabs, fireEvent, waitFor, within, registerHistoryAction } = ui
  const expect = {
    main: { text: 'Switch to mainswitch You are already on this branch.', locked: true },
    'origin/main': { text: 'Switch to origin/mainswitch You already have this branch as main. Switch to that one.', locked: true },
    feature: { text: 'Switch to featureswitch Save your changes first (3 files).', locked: true },
    linked: { text: 'Switch to linkedswitch Another folder of this clone has this branch open: /fixture/linked', locked: true },
    'origin/topic': { text: 'Switch to origin/topicswitch', locked: false },
  }
  for (const [name, entry] of Object.entries(expect)) {
    const menu = await menuOf(pill(name), name === 'feature' ? 'click' : 'contextMenu')
    assert.deepEqual(entries(menu), [entry], name)
    assert.ok(!entry.locked || menu.querySelector('.lock'), `${name} shows a lock`)
    await closeMenu(menu)
  }
  // Esc closed the menus and left the clone page open.
  assert.ok(page())
  const previews = native.calls.filter((c) => c.name === 'PreviewSwitch').map((c) => c.args.slice(2))
  assert.deepEqual(previews, [['main', false], ['origin/main', true], ['feature', false], ['linked', false], ['origin/topic', true]])
  // A locked entry does nothing when chosen.
  const locked = await menuOf(pill('feature'))
  await fireEvent.click(locked.querySelector('[role="menuitem"]'))
  assert.equal(native.calls.some((c) => c.name === 'SwitchBranch'), false)
  await closeMenu(locked)

  // A commit has no action yet; an action registered for commits joins its
  // menu with no change to the menu or the graph.
  const commit = tabs.getByText('First version').closest('.history-row')
  let menu = await menuOf(commit)
  assert.deepEqual(entries(menu), [])
  assert.ok(within(menu).getByText('Nothing to do with this saved version yet.'))
  await closeMenu(menu)
  const ran = []
  const remove = registerHistoryAction({
    id: 'test-only', label: () => ({ key: 'Pin this version' }), kinds: ['commit'], mutating: false, calls: [],
    preflight: async () => ({ available: true }), run: async (node) => { ran.push(node) },
  })
  t.after(remove)
  menu = await menuOf(commit)
  assert.deepEqual(entries(menu), [{ text: 'Pin this version', locked: false }])
  await fireEvent.click(menu.querySelector('[role="menuitem"]'))
  await waitFor(() => assert.deepEqual(ran, [{ kind: 'commit', hash: hash('b'), branch: '' }]))
  assert.equal(ui.window.document.querySelector('.history-menu'), null)
  remove()
  // A branch pill still lists only switch.
  menu = await menuOf(pill('main'))
  assert.deepEqual(entries(menu).map((e) => e.text.split('switch')[0]), ['Switch to main'])
  await closeMenu(menu)
  assert.deepEqual(native.unexpected, [])
})

test('switching from the History menu moves You are here, and Go back returns (#549)', async (t) => {
  const ui = await historyMenus(t)
  const { native, pill, menuOf, fireEvent, waitFor, page, setPage } = ui
  const doc = ui.window.document
  const reads = () => native.calls.filter((c) => c.name === 'GetRepoHistory').length
  const menu = await menuOf(pill('origin/topic'))
  const before = reads()
  // After the switch the host's status pass names the clone's new branch; the graph
  // reads it again and You are here is on topic's commit.
  setPage({ ...historyPage, branches: [...switchBranches, { name: 'topic', remote: false, hash: hash('d') }], head: 'topic', headHash: hash('d'), next: '' })
  await fireEvent.click(menu.querySelector('[role="menuitem"]'))
  const toast = await waitFor(() => {
    const found = doc.querySelector('.history-toast')
    assert.ok(found)
    return found
  })
  assert.equal(toast.querySelector('span').textContent, 'You are on topic. 2 files in the folder changed.')
  assert.deepEqual(native.calls.find((c) => c.name === 'SwitchBranch').args, [source, target, 'origin/topic', true])
  native.emit('status:updated', { schema: 1, sequence: 13, operationID: '9', configRevision: 1, payload: [status(target, 'behind', { branch: 'topic' }), status(other, 'dirty')] })
  await waitFor(() => assert.ok(reads() > before))
  const rowOf = (subject) => [...page().querySelectorAll('.history-row')].find((r) => r.textContent.includes(subject))
  await waitFor(() => assert.ok(rowOf('Incoming one').querySelector('.node.here')))
  assert.equal(rowOf('Main work').querySelector('.node.here'), null)
  assert.ok(rowOf('Incoming one').querySelector('.halo.arrive'), 'You are here arrives at its new commit')

  // Go back runs the same switch to the branch before.
  const back = [...toast.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Go back')
  await fireEvent.click(back)
  await waitFor(() => assert.equal(native.calls.filter((c) => c.name === 'SwitchBranch').length, 2))
  assert.deepEqual(native.calls.filter((c) => c.name === 'SwitchBranch')[1].args, [source, target, 'main', false])
  await waitFor(() => assert.equal(doc.querySelector('.history-toast span')?.textContent, 'You are on main. 2 files in the folder changed.'))
  assert.deepEqual(native.unexpected, [])
})

test('a writable host switches from the History menu; a read-only host locks it and its bridge refuses (#549)', async (t) => {
  const ui = await historyMenus(t)
  const { native, pill, menuOf, entries, closeMenu, fireEvent, waitFor, defaultBundle, REMOTE_CAPABILITIES, bridgeFor } = ui
  const doc = ui.window.document

  // A remote session whose host greeted it as writable runs the switch.
  defaultBundle.capabilities.set({ ...REMOTE_CAPABILITIES, gitWrites: true })
  let menu = await menuOf(pill('origin/topic'))
  assert.deepEqual(entries(menu), [{ text: 'Switch to origin/topicswitch', locked: false }])
  await fireEvent.click(menu.querySelector('[role="menuitem"]'))
  await waitFor(() => assert.equal(doc.querySelector('.history-toast span')?.textContent, 'You are on topic. 2 files in the folder changed.'))
  assert.deepEqual(native.calls.filter((c) => c.name === 'SwitchBranch').map((c) => c.args), [[source, target, 'origin/topic', true]])

  // A read-only host: the entry is locked with the read-only reason before
  // any preflight, and the bridge refuses the call.
  defaultBundle.capabilities.set({ ...REMOTE_CAPABILITIES, gitWrites: false })
  const previews = native.calls.filter((c) => c.name === 'PreviewSwitch').length
  menu = await menuOf(pill('origin/topic'))
  assert.deepEqual(entries(menu), [{ text: 'Switch to origin/topicswitch This host is read-only', locked: true }])
  assert.ok(menu.querySelector('.lock'))
  await closeMenu(menu)
  assert.equal(native.calls.filter((c) => c.name === 'PreviewSwitch').length, previews, 'no preflight for a refused call')
  await assert.rejects(bridgeFor(defaultBundle).switchBranch(source, target, 'origin/topic', true), (e) => e.name === 'ReadOnlyError')
  assert.equal(native.calls.filter((c) => c.name === 'SwitchBranch').length, 1)
})

// Save and publish (#550): the identity, files, checks and description of a
// save; the shortcut; a check that locks Save version with one sentence; the
// publish track; the confirmation of a new branch; and Bring in updates.
const plan = (extra = {}) => ({
  account, name: 'Demo User', email: 'demo@example.invalid', branch: 'main',
  files: [{ path: 'README.md', kind: 'modified' }, { path: 'notes/new.txt', kind: 'untracked' }], ...extra,
})
const dirtyDetail = async (_s, repo) => ({ branch: 'main', ahead: 0, behind: 0, changed: [{ kind: 'modified', path: 'README.md' }], untracked: ['notes/new.txt'], incoming: [], repo })

test('Save version commits the ticked files from the Changes tab, and new files start unticked (#550)', async (t) => {
  const message = 'Añade la guía\n\nSegunda línea: ñandú, 日本'
  const ui = await dashboard(t, { responses: { GetRepoDetail: dirtyDetail, GetCommitPlan: async () => plan(), CommitChanges: async () => ({ hash: 'a'.repeat(40) }) } })
  const { fireEvent, waitFor, within, row, page, native } = ui
  await fireEvent.click(row(otherKey))
  const save = await waitFor(() => {
    const found = page()?.querySelector('form.save')
    assert.ok(found && within(found).getByText('Demo User'))
    return found
  })
  const panel = within(save)
  assert.ok(panel.getByText('Saved as'))
  assert.ok(panel.getByText('demo@example.invalid'))
  const box = (path) => panel.getByText(path).closest('label').querySelector('input[type="checkbox"]')
  assert.equal(box('README.md').checked, true)
  assert.equal(box('notes/new.txt').checked, false, 'a new file starts unticked')
  assert.equal(save.querySelectorAll('.checks li.ok').length, 5, 'every check passes, in green')
  assert.ok(panel.getByText('On the branch main'))
  const button = panel.getByRole('button', { name: /^Save version/ })
  assert.equal(button.disabled, true, 'a version needs a description')
  assert.ok(within(button).getByText('commit'))

  const field = panel.getByPlaceholderText('What changed?')
  await fireEvent.input(field, { target: { value: message } })
  await waitFor(() => assert.equal(button.disabled, false))
  await fireEvent.keyDown(field, { key: 'Enter', ctrlKey: true })
  await waitFor(() => assert.deepEqual(native.calls.filter((c) => c.name === 'CommitChanges').map((c) => c.args), [[source, other, ['README.md'], message]]))
  await waitFor(() => assert.equal(field.value, ''))
  assert.deepEqual(native.unexpected, [])
})

test('a check that fails locks Save version with one sentence (#550)', async (t) => {
  const ui = await dashboard(t, { responses: { GetCommitPlan: async () => plan({ blocked: 'partially_staged' }), CommitChanges: async () => ({}) } })
  const { fireEvent, waitFor, within, row, page, native } = ui
  await fireEvent.click(row(otherKey))
  await waitFor(() => assert.ok(page()))
  await fireEvent.click(within(page()).getByRole('button', { name: 'History' }))
  const panel = await waitFor(() => {
    const found = page().querySelector('.history-panel form.save')
    assert.ok(found && within(found).getByText(/^A file has some changes staged and others not/))
    return found
  })
  assert.ok(panel.querySelector('.locked .lock'))
  assert.equal(panel.querySelectorAll('.checks li.ok').length, 4)
  assert.ok(within(panel).getByText('No file staged in part').closest('li').querySelector('.lock'))
  const button = within(panel).getByRole('button', { name: /^Save version/ })
  assert.equal(button.disabled, true)
  await fireEvent.keyDown(within(panel).getByPlaceholderText('What changed?'), { key: 'Enter', metaKey: true })
  assert.deepEqual(native.calls.filter((c) => c.name === 'CommitChanges'), [])
  // The Git terms toggle applies to the panel too.
  assert.ok(within(button).getByText('commit'))
  await fireEvent.click(within(page()).getByRole('switch', { name: 'Git terms' }))
  await waitFor(() => assert.equal(within(button).queryByText('commit'), null))
})

test('Publish slides the cloud to where the published copy will reach, and explains a refusal (#550)', async (t) => {
  const answer = Promise.withResolvers()
  const ui = await dashboard(t, {
    rows: [status(target, 'ahead', { ahead: 2 }), status(other, 'dirty')],
    responses: { PushBranch: () => answer.promise },
  })
  const { fireEvent, waitFor, within, row, page, native } = ui
  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(page()))
  await fireEvent.click(within(page()).getByRole('button', { name: 'History' }))
  const panel = await waitFor(() => {
    const found = page().querySelector('.history-panel')
    assert.ok(found && within(found).getByText(/^Publishing only adds/))
    return found
  })
  const track = panel.querySelector('.track')
  assert.equal(track.querySelectorAll('.ring').length, 2)
  const publish = within(panel).getByRole('button', { name: /^Publish 2 versions/ })
  assert.ok(within(publish).getByText('push'))
  await fireEvent.mouseEnter(publish)
  assert.ok(track.classList.contains('hover'), 'hovering shows the ghost cloud')
  await fireEvent.click(publish)
  await waitFor(() => assert.ok(track.classList.contains('sliding')))
  assert.deepEqual(native.calls.filter((c) => c.name === 'PushBranch').map((c) => c.args), [[source, target, false]])
  answer.resolve({ problem: { code: 'git.protected_branch', hint: 'error.git.protected_branch' } })
  await waitFor(() => assert.ok(within(panel).getByText('Protected branch')))
  assert.ok(!track.classList.contains('sliding'), 'the cloud goes back')
  assert.deepEqual(native.unexpected, [])
})

test('a branch with no published copy asks before it publishes, and incoming versions come in with the pull (#550)', async (t) => {
  const ui = await dashboard(t, {
    rows: [status(target, 'behind'), status(other, 'no upstream')],
    responses: { PushBranch: async () => ({}) },
  })
  const { fireEvent, waitFor, within, row, page, native } = ui
  await fireEvent.click(row(otherKey))
  await waitFor(() => assert.ok(page()))
  await fireEvent.click(within(page()).getByRole('button', { name: 'History' }))
  const panel = await waitFor(() => {
    const found = page().querySelector('.history-panel')
    assert.ok(found && within(found).getByRole('button', { name: /^Publish this branch/ }))
    return found
  })
  await fireEvent.click(within(panel).getByRole('button', { name: /^Publish this branch/ }))
  assert.deepEqual(native.calls.filter((c) => c.name === 'PushBranch'), [], 'nothing is published before the yes')
  await waitFor(() => assert.ok(within(panel).getByText('Gitbox will create main on origin and follow it from now on.')))
  await fireEvent.click(within(panel).getByRole('button', { name: 'Publish to origin' }))
  await waitFor(() => assert.deepEqual(native.calls.filter((c) => c.name === 'PushBranch').map((c) => c.args), [[source, other, true]]))

  await fireEvent.click(within(page()).getByRole('button', { name: 'Back to the list' }))
  await waitFor(() => assert.equal(page(), null))
  await fireEvent.click(row(targetKey))
  await waitFor(() => assert.ok(page()))
  await fireEvent.click(within(page()).getByRole('button', { name: 'History' }))
  const update = await waitFor(() => within(page().querySelector('.history-panel')).getByRole('button', { name: /^Bring in updates/ }))
  assert.ok(within(update).getByText('pull --ff-only'))
  await fireEvent.click(update)
  await waitFor(() => assert.deepEqual(native.calls.filter((c) => c.name === 'PullRepo').map((c) => c.args), [[source, target]]))
})
