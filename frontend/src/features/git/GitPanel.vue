<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { bindings, BridgeError, call, explanation, type gitversion, type vault } from '../../bridge'
import { useGit } from './store'
import CommitDiff from './CommitDiff.vue'
import { defaultCommitTemplate, formatCommitMessage } from './commitMessage'

const props = defineProps<{
  sessionId: string
  fileId: string
  dirty: { fileId: string; path: string }[]
}>()
const emit = defineEmits<{ close: []; refresh: []; restored: [node: vault.Node] }>()
const git = useGit()
const { settings, status, commit, sync, autoCommit, autoCommitLabel, autoCommitJob } = storeToRefs(git)
const dialog = useTemplateRef('dialog')
const pending = ref('')
const error = ref('')
const notice = ref('')
const setup = ref<'trust' | 'init' | 'remote'>()
const selected = ref<string[]>([])
const message = ref('')
const messageEdited = ref(false)
let messageAuto = ''
const defaultTemplate = defaultCommitTemplate
const autoEnabled = ref(false)
const autoAll = ref(false)
const autoTemplate = ref(defaultTemplate)
const autoPreview = ref('')
const autoTemplateError = ref('')
const comparison = ref<{ label: string; value: gitversion.Comparison }>()
const history = ref<gitversion.History>()
const historyFile = ref('')
const version = ref<{ commitId: string; value: gitversion.Version }>()
const cancelled = ref(false)
const restoreReview = ref(false)
const staged = computed(() => status.value?.changes.filter(change => change.staged !== '.') ?? [])
const unstaged = computed(() => status.value?.changes.filter(change => change.unstaged !== '.') ?? [])
const selectedChanges = computed(() => unstaged.value.filter(change => selected.value.includes(change.path)))
const messageTemplate = computed(() => settings.value?.autoCommitTemplate || defaultTemplate)
const messagePath = computed(() => selectedChanges.value[0]?.path ?? '')
const unsavedSelection = computed(() => props.dirty.filter(item => selectedChanges.value.some(change =>
  [change.path, change.oldPath].some(path => path.toLowerCase() === item.path.toLowerCase()),
)))
const omittedImages = computed(() => unstaged.value.filter(change => !selected.value.includes(change.path) &&
  /\.(svg|png|jpe?g|gif|webp)$/i.test(change.path)))
const locked = computed(() => !!pending.value || !!commit.value || !!sync.value || !!setup.value)
const autoChanged = computed(() => autoEnabled.value !== !!settings.value?.autoCommit ||
  autoAll.value !== !!settings.value?.autoCommitAll ||
  autoTemplate.value !== (settings.value?.autoCommitTemplate ?? defaultTemplate))
const syncLabels = { fetch: 'Fetch', pull: 'Pull', push: 'Push' } as const
let alive = true
let previous: HTMLElement | null = null

type Job = { sessionId: string; jobId: string }

watch([() => settings.value?.autoCommit, () => settings.value?.autoCommitAll,
  () => settings.value?.autoCommitTemplate, () => settings.value?.trusted],
  ([enabled, all, template]) => {
    autoEnabled.value = !!enabled
    autoAll.value = !!all
    autoTemplate.value = template || defaultTemplate
  }, { immediate: true })

watch(autoAll, all => {
  if (all) autoEnabled.value = false
})

function syncCommitMessage() {
  if (messageEdited.value) return
  const next = formatCommitMessage(messageTemplate.value, new Date(), messagePath.value)
  messageAuto = next
  message.value = next
}

function refreshCommitMessage() {
  messageEdited.value = false
  syncCommitMessage()
}

function onMessageInput(event: Event) {
  const target = event.target as HTMLTextAreaElement | null
  message.value = target?.value ?? ''
  messageEdited.value = message.value !== messageAuto
}

watch([messageTemplate, messagePath], syncCommitMessage, { immediate: true })

watch([autoTemplate, () => settings.value?.trusted && !!settings.value?.autoCommitTemplate], ([template, ready], _, onCleanup) => {
  autoPreview.value = ''
  autoTemplateError.value = ''
  if (!ready) return
  let current = true
  const timer = setTimeout(async () => {
    try {
      const sample = await call(() => bindings.PreviewGitAutoCommit({ sessionId: props.sessionId, template }))
      if (current) autoPreview.value = sample.message
    } catch (reason) {
      if (current) autoTemplateError.value = explanation(reason)
    }
  }, 140)
  onCleanup(() => { current = false; clearTimeout(timer) })
}, { immediate: true })

watch(() => autoCommit.value?.outcome.oid, oid => {
  if (!oid) return
  history.value = undefined
  version.value = undefined
  comparison.value = undefined
})

function saveAutoCommit() {
  void run(async job => {
    const saved = await call(() => bindings.SetGitAutoCommit({
      ...job, enabled: autoEnabled.value, all: autoAll.value, template: autoTemplate.value,
    }))
    if (alive) settings.value = saved
  })
}

async function run(action: (job: Job) => Promise<void>, recover = false) {
  if (pending.value) return
  const job = { sessionId: props.sessionId, jobId: crypto.randomUUID() }
  pending.value = job.jobId
  error.value = ''
  notice.value = ''
  try {
    await action(job)
  } catch (reason) {
    if (!alive) return
    error.value = explanation(reason)
    if (recover) {
      try { await reload(job) } catch { /* The original error remains visible. */ }
    }
  } finally {
    if (alive) pending.value = ''
  }
}

async function reload(job: Job) {
  const config = await call(() => bindings.GitSettings(job))
  if (!alive) return
  settings.value = config
  if (config.available && config.trusted) {
    const snapshot = await call(() => bindings.GitStatus(job))
    if (!alive) return
    status.value = snapshot
    selected.value = selected.value.filter(path => snapshot.changes.some(change => change.path === path && change.allowed))
    const checked = await call(() => bindings.GitSettings(job))
    if (alive) settings.value = checked
  } else {
    status.value = undefined
  }
}

function confirmSettings() {
  const state = settings.value
  const action = setup.value
  if (!state || !action) return
  void run(async job => {
    if (action === 'trust') await call(() => bindings.TrustRepository({ ...job, trusted: true, root: state.root }))
    if (action === 'init') await call(() => bindings.InitRepository({ ...job, branch: state.initBranch, root: state.root }))
    if (action === 'remote') await call(() => bindings.SetGitRemote({ ...job, enabled: true }))
    if (!alive) return
    setup.value = undefined
    await reload(job)
  }, true)
}

function disable(remote: boolean) {
  const root = settings.value?.root
  if (!root) return
  void run(async job => {
    if (remote) await call(() => bindings.SetGitRemote({ ...job, enabled: false }))
    else await call(() => bindings.TrustRepository({ ...job, trusted: false, root }))
    if (!alive) return
    comparison.value = undefined
    history.value = undefined
    version.value = undefined
    await reload(job)
  })
}

function diff(change: gitversion.Change, side: 'staged' | 'worktree') {
  const snapshotId = status.value?.id
  if (!snapshotId) return
  comparison.value = undefined
  void run(async job => {
    const value = await call(() => bindings.GitDiff({ ...job, snapshotId, changeId: change.id, side }))
    if (alive) comparison.value = { value, label: change.oldPath ? change.oldPath + ' → ' + change.path : change.path }
  })
}

function readHistory(fileId: string, cursor = '') {
  version.value = undefined
  restoreReview.value = false
  void run(async job => {
    const result = await call(() => bindings.GitHistory({ ...job, fileId, cursor }))
    if (alive) {
      historyFile.value = fileId
      history.value = result
    }
  })
}

function show(commitId: string) {
  restoreReview.value = false
  void run(async job => {
    const value = await call(() => bindings.GitShow({ ...job, commitId, fileId: historyFile.value }))
    if (alive) version.value = { commitId, value }
  })
}

function restore() {
  const item = version.value
  if (!item || !historyFile.value) return
  void run(async job => {
    const node = await call(() => bindings.GitRestore({ ...job, commitId: item.commitId, fileId: historyFile.value }))
    if (!alive) return
    restoreReview.value = false
    notice.value = 'Копия сохранена как ' + node.path
    emit('restored', node)
    await reload(job)
  })
}

function prepareCommit() {
  const snapshotId = status.value?.id
  if (!snapshotId) return
  void run(async job => {
    const plan = await call(() => bindings.PrepareCommit({
      ...job, snapshotId, changeIds: selectedChanges.value.map(change => change.id),
      message: message.value, dirtyIds: props.dirty.map(item => item.fileId),
    }))
    if (alive) {
      commit.value = plan
      cancelled.value = false
      await reload(job)
    }
  }, true)
}

function planRequest(job: Job, planId: string, action = '') {
  return { ...job, planId, action, dirtyIds: props.dirty.map(item => item.fileId) }
}

function confirmCommit() {
  const plan = commit.value
  if (!plan) return
  cancelled.value = true
  void run(async job => {
    const result = await call(() => bindings.ConfirmCommit(planRequest(job, plan.id)))
    if (!alive) return
    status.value = result.status
    commit.value = undefined
    selected.value = []
    refreshCommitMessage()
    comparison.value = undefined
    notice.value = 'Коммит ' + result.oid
    emit('refresh')
  }, true)
}

function cancelCommit(action: 'keep' | 'unstage' | 'dismiss', close = false) {
  const plan = commit.value
  if (!plan) return
  cancelled.value = true
  void run(async job => {
    const result = await call(() => bindings.CancelCommit(planRequest(job, plan.id, action)))
    if (!alive) return
    status.value = result
    if (action !== 'keep') commit.value = undefined
    if (action !== 'unstage') notice.value = 'Проверьте пути в разделе «Подготовлено».'
    if (close) emit('close')
  }, true)
}

function prepareSync(action: keyof typeof syncLabels) {
  void run(async job => {
    const review = await call(() => bindings.PrepareSync(planRequest(job, '', action)))
    if (alive) sync.value = review
  }, true)
}

function finishSync(confirm: boolean, close = false) {
  const plan = sync.value
  if (!plan) return
  void run(async job => {
    if (!confirm) {
      await call(() => bindings.CancelSync(planRequest(job, plan.id)))
      if (alive) sync.value = undefined
    } else {
      try {
        const result = await call(() => bindings.ConfirmSync(planRequest(job, plan.id)))
        if (alive) {
          status.value = result.status
          notice.value = 'Синхронизация завершена.'
        }
      } finally {
        if (alive) {
          sync.value = undefined
          if (plan.action === 'pull') emit('refresh')
        }
      }
    }
    if (close && alive) emit('close')
  }, confirm)
}

async function stop() {
  if (!pending.value) return
  try {
    await call(() => bindings.CancelGit({ sessionId: props.sessionId, jobId: pending.value }))
  } catch (reason) {
    if (alive) error.value = reason instanceof BridgeError ? reason.message : 'Остановить Git не удалось.'
  }
}

function closePanel() {
  if (pending.value) return
  if (commit.value) cancelCommit('dismiss', true)
  else if (sync.value) finishSync(false, true)
  else emit('close')
}

onMounted(() => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  dialog.value?.showModal()
  void run(async job => {
    await git.ready()
    if (alive) await reload(job)
  })
})
onBeforeUnmount(() => {
  if (pending.value) void stop()
  alive = false
  dialog.value?.close()
  previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog git-dialog" aria-labelledby="git-title" @cancel.prevent="closePanel">
    <header class="git-header">
      <h2 id="git-title">Git</h2>
      <div class="row-actions">
        <button v-if="pending" class="button" @click="stop">Остановить Git</button>
        <button class="ghost" :disabled="!!pending" @click="closePanel">Закрыть Git</button>
      </div>
    </header>
    <p v-if="pending" role="status">Git выполняет операцию…</p>
    <p v-if="error" class="message error" role="alert">{{ error }}</p>
    <p v-if="notice" class="message" role="status">{{ notice }}</p>
    <p v-if="autoCommitLabel" class="message" role="status">{{ autoCommitLabel }}</p>
    <p v-if="settings?.readOnly" class="message error" role="alert">Запись приостановлена. Проверьте рабочую папку во внешнем Git и обновите статус.</p>
    <p v-if="settings && !settings.available">Git for Windows не найден.</p>
    <template v-else-if="settings">
      <p class="git-path">{{ settings.root }}</p>
      <p v-if="settings.parent">Выберите корневую папку репозитория в диалоге открытия базы. <code>{{ settings.parent }}</code></p>
      <template v-else-if="!settings.trusted">
        <p>{{ settings.exists ? 'Для работы с репозиторием требуется доверие.' : 'В этой папке пока нет репозитория.' }}</p>
        <button v-if="settings.exists" class="button" :disabled="locked" @click="setup = 'trust'">Подключить репозиторий</button>
        <button v-else class="button" :disabled="locked" @click="setup = 'init'">Создать репозиторий</button>
      </template>
      <section v-if="setup" class="git-section" aria-label="Подтверждение настроек Git">
        <p v-if="setup === 'init'">Создать репозиторий в этой папке с начальной веткой <code>{{ settings.initBranch }}</code>?</p>
        <p v-if="setup !== 'remote'">Настройки Git, фильтры, hooks и внешние помощники могут запускать программы. Подключайте только доверенный репозиторий.</p>
        <p v-else>Разрешить Fetch, Pull и Push для этой базы? Каждая операция потребует подтверждения.</p>
        <div class="row-actions">
          <button class="button primary" :disabled="!!pending" @click="confirmSettings">
            {{ setup === 'init' ? 'Подтвердить создание' : setup === 'trust' ? 'Доверять репозиторию' : 'Разрешить синхронизацию' }}
          </button>
          <button class="ghost" :disabled="!!pending" @click="setup = undefined">Отмена</button>
        </div>
      </section>
      <template v-if="settings.trusted">
        <div v-if="status" class="git-summary">
          <strong>{{ status.branch || 'Detached HEAD' }}</strong>
          <code>{{ status.head?.slice(0, 12) || 'Нет первого коммита' }}</code>
          <span v-if="status.upstream">{{ status.upstream }} · исходящих {{ status.ahead }} · входящих {{ status.behind }}</span>
          <span v-else>Нет отслеживаемой ветки</span>
        </div>
        <div class="row-actions">
          <button class="button" :disabled="!!pending" @click="run(reload)">Обновить статус</button>
          <button class="ghost" :disabled="locked" @click="disable(false)">Отозвать доверие</button>
          <button v-if="settings.remoteEnabled" class="ghost" :disabled="locked" @click="disable(true)">Выключить синхронизацию</button>
          <button v-else class="ghost" :disabled="locked" @click="setup = 'remote'">Настроить синхронизацию</button>
          <template v-if="status && settings.remoteEnabled">
            <button v-for="(label, action) in syncLabels" :key="action" class="button" :disabled="locked" @click="prepareSync(action)">{{ label }}</button>
          </template>
        </div>
        <form class="git-section git-form git-auto-form" aria-label="Автокоммит" @submit.prevent="saveAutoCommit">
          <h3>Автокоммит</h3>
          <label class="git-checkbox"><input v-model="autoEnabled" type="checkbox" :disabled="locked || !!autoCommitJob || autoAll"> Коммитить при сохранении</label>
          <label class="git-checkbox"><input v-model="autoAll" type="checkbox" :disabled="locked || !!autoCommitJob"> Коммитить любые изменения</label>
          <p class="git-help">Любые изменения, внесённые в Атласе: сохранение, создание, перемещение, копирование, удаление, отмена, генерация и правки ассистента, импорт изображений и восстановление версии.</p>
          <label for="git-auto-template">Шаблон сообщения автокоммита</label>
          <textarea
            id="git-auto-template" v-model="autoTemplate" rows="2" :disabled="locked || !!autoCommitJob"
            aria-describedby="git-auto-macros" :aria-invalid="!!autoTemplateError"
          />
          <p v-pre id="git-auto-macros" class="git-help"><code>{date}</code> — дата, <code>{time}</code> — время, <code>{file}</code> — имя файла, <code>{path}</code> — путь от корня. <code>{{</code> и <code>}}</code> — обычные скобки.</p>
          <p v-if="autoPreview" class="git-template-preview" role="status">Пример <code>{{ autoPreview }}</code></p>
          <p v-if="autoTemplateError" class="message error" role="alert">{{ autoTemplateError }}</p>
          <div class="row-actions">
            <button type="submit" class="button" :disabled="locked || !!autoCommitJob || !autoChanged || !autoPreview">Сохранить настройки автокоммита</button>
            <button
              type="button" class="ghost" :disabled="locked || !!autoCommitJob || autoTemplate === defaultTemplate"
              @click="autoTemplate = defaultTemplate"
            >Сбросить шаблон</button>
          </div>
        </form>
        <template v-if="status">
          <p v-if="status.busy" class="message error">В репозитории есть незавершённая операция Git.</p>

          <section v-if="sync" class="git-section" aria-label="Подтверждение синхронизации">
            <h3>{{ sync.action === 'pull' ? 'Fast-forward pull' : sync.action === 'push' ? 'Push' : 'Fetch' }}</h3>
            <p>{{ sync.branch }} · {{ sync.remote }} · <code>{{ sync.target }}</code></p>
            <template v-if="sync.action === 'push'">
              <p>Исходный коммит <code>{{ sync.head }}</code>. Git передаёт историю, включая ранее удалённые файлы.</p>
              <ul class="git-list"><li v-for="item in sync.commits" :key="item.oid">{{ item.oid.slice(0, 8) }} · {{ item.subject }}</li></ul>
              <ul class="git-list"><li v-for="path in sync.paths" :key="path">{{ path }}</li></ul>
            </template>
            <div class="row-actions">
              <button class="button primary" :disabled="!!pending" @click="finishSync(true)">Подтвердить синхронизацию</button>
              <button class="ghost" :disabled="!!pending" @click="finishSync(false)">Отмена</button>
            </div>
          </section>

          <section v-if="commit" class="git-section" aria-label="Подготовленный коммит">
            <h3>{{ cancelled ? 'Подготовленные изменения' : 'Проверьте коммит' }}</h3>
            <div class="git-commit-meta">
              <span class="git-branch">{{ commit.branch }}</span>
              <p class="git-commit-message">{{ commit.message }}</p>
            </div>
            <CommitDiff :diff="commit.diff" :paths="commit.paths" />
            <div class="row-actions">
              <button v-if="!cancelled" class="button primary" :disabled="!!pending" @click="confirmCommit">Подтвердить коммит</button>
              <button v-if="!cancelled" class="ghost" :disabled="!!pending" @click="cancelCommit('keep')">Отменить коммит</button>
              <button v-if="cancelled && commit.head" class="button" :disabled="!!pending" @click="cancelCommit('unstage')">Снять подготовку</button>
              <button v-if="cancelled" class="ghost" :disabled="!!pending" @click="cancelCommit('dismiss')">Оставить подготовку</button>
              <span v-if="cancelled && !commit.head">До первого коммита подготовленные файлы остаются в индексе Git.</span>
            </div>
          </section>

          <section class="git-section git-changes">
            <h3>Подготовлено <span class="git-count">{{ staged.length }}</span></h3>
            <p v-if="!staged.length">Нет подготовленных изменений.</p>
            <p v-else-if="!commit">Упрощённый коммит доступен при пустом индексе Git.</p>
            <ul v-if="staged.length" class="git-list git-change-list">
              <li v-for="change in staged" :key="change.id">
                <span>{{ change.staged }} · {{ change.oldPath ? change.oldPath + ' → ' : '' }}{{ change.path }}</span>
                <button class="link-button" :aria-label="'Сравнить подготовленное ' + change.path" :disabled="!!pending || !change.allowed" @click="diff(change, 'staged')">Сравнить подготовленное</button>
              </li>
            </ul>
            <h3>Рабочая папка <span class="git-count">{{ unstaged.length }}</span></h3>
            <p v-if="!unstaged.length">Нет изменений в рабочей папке.</p>
            <ul v-if="unstaged.length" class="git-list git-change-list">
              <li v-for="change in unstaged" :key="change.id">
                <label>
                  <input v-model="selected" type="checkbox" :value="change.path" :disabled="locked || !change.allowed || change.conflict || !!staged.length">
                  {{ change.unstaged }} · {{ change.oldPath ? change.oldPath + ' → ' : '' }}{{ change.path }}<span v-if="change.conflict"> · конфликт</span>
                </label>
                <button class="link-button" :aria-label="'Сравнить ' + change.path" :disabled="!!pending || !change.allowed" @click="diff(change, 'worktree')">Сравнить</button>
              </li>
            </ul>
            <div v-if="comparison" class="git-comparison">
              <h4>{{ comparison.label }}</h4>
              <pre v-if="comparison.value.text" class="git-code">{{ comparison.value.text }}</pre>
              <div v-if="comparison.value.before || comparison.value.after" class="git-images">
                <figure v-for="side in (['before', 'after'] as const)" :key="side">
                  <figcaption>{{ side === 'before' ? 'До' : 'После' }}</figcaption>
                  <img v-if="comparison.value[side]" :src="'data:' + comparison.value[side]?.mime + ';base64,' + comparison.value[side]?.base64" :alt="comparison.label">
                  <span v-else>Файл отсутствует</span>
                </figure>
              </div>
            </div>
            <form v-if="!commit && unstaged.length" class="git-form" @submit.prevent="prepareCommit">
              <label>
                Сообщение коммита
                <textarea
                  :value="message" rows="2" maxlength="16000" :disabled="locked" required
                  aria-describedby="git-commit-message-hint" @input="onMessageInput"
                />
              </label>
              <p id="git-commit-message-hint" class="git-help">Сообщение подставлено по шаблону из настроек Git. Его можно изменить вручную.</p>
              <p v-if="unsavedSelection.length">Сохраните выбранные вкладки перед коммитом. {{ unsavedSelection.map(item => item.path).join(', ') }}</p>
              <p v-else-if="dirty.length">Есть несохранённые вкладки. В Git попадут сохранённые версии.</p>
              <p v-if="selectedChanges.length && omittedImages.length">Проверьте ссылки на изображения вне списка коммита. {{ omittedImages.map(item => item.path).join(', ') }}</p>
              <p v-if="selectedChanges.length">Git подготовит выбранные файлы перед показом итогового diff.</p>
              <button
                class="button" type="submit"
                :disabled="locked || !status.branch || status.busy || !!staged.length || !selectedChanges.length || !!unsavedSelection.length || !message.trim()"
              >Подготовить коммит</button>
            </form>
          </section>

          <section class="git-section">
            <h3>История</h3>
            <div class="row-actions">
              <button class="button" :disabled="locked" @click="readHistory('')">История репозитория</button>
              <button class="button" :disabled="locked || !fileId" @click="readHistory(fileId)">История файла</button>
            </div>
            <p v-if="history && !history.items.length">История пуста.</p>
            <ol v-if="history?.items.length" class="git-list">
              <li v-for="item in history.items" :key="item.oid">
                <span>{{ item.subject }} · {{ item.author }} · <time :datetime="item.time">{{ item.time.slice(0, 10) }}</time> · {{ item.oid.slice(0, 8) }}</span>
                <button v-if="item.path" class="link-button" :disabled="!!pending" @click="show(item.oid)">Открыть версию</button>
              </li>
            </ol>
            <button v-if="history?.nextCursor" class="button" :disabled="!!pending" @click="readHistory(historyFile, history.nextCursor)">Следующая страница</button>
            <div v-if="version" class="git-comparison">
              <h4>{{ version.value.path }} · {{ version.commitId.slice(0, 8) }}</h4>
              <img v-if="version.value.asset" :src="'data:' + version.value.asset.mime + ';base64,' + version.value.asset.base64" :alt="version.value.path">
              <pre v-else class="git-code">{{ version.value.text }}</pre>
              <div class="row-actions">
                <button v-if="!restoreReview" class="button" :disabled="locked || settings.readOnly" @click="restoreReview = true">Восстановить копией</button>
                <template v-else>
                  <p>Будет создан новый файл рядом с открытым документом.</p>
                  <button class="button primary" :disabled="locked || settings.readOnly" @click="restore">Создать копию</button>
                  <button class="ghost" :disabled="!!pending" @click="restoreReview = false">Отмена</button>
                </template>
              </div>
            </div>
          </section>
        </template>
      </template>
    </template>
    <button v-if="!settings && !pending" class="button" @click="run(reload)">Повторить</button>
  </dialog>
</template>
