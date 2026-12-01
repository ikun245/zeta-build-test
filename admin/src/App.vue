<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'

interface Domain {
  url: string
  enabled: boolean
}

interface App {
  id: string
  name: string
  version: number
  domains: Domain[]
}

interface Build {
  id: number
  appId: string
  platform: 'android' | 'ios'
  runId: number | null
  createdAt: string
}

interface Run {
  id: number
  status: string
  conclusion: string
  html_url: string
}

interface BuildView {
  build: Build
  run: Run | null
  error?: string
}

class APIError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

const token = ref('')
const username = ref('')
const password = ref('')
const loading = ref(false)
const apps = ref<App[]>([])
const dialog = ref(false)
const editing = ref(false)
const form = ref<App>({ id: '', name: '', version: 0, domains: [{ url: '', enabled: true }] })
const buildsDialog = ref(false)
const buildApp = ref<App | null>(null)
const buildRows = ref<BuildView[]>([])
const buildLoading = ref(false)

async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  if (token.value) headers.Authorization = `Bearer ${token.value}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const response = await fetch(path, {
    method,
    headers,
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    cache: 'no-store',
  })
  if (response.status === 401 && path !== '/api/auth/login') {
    token.value = ''
    apps.value = []
  }
  if (!response.ok) {
    let message = `请求失败（HTTP ${response.status}）`
    const text = await response.text()
    if (text) {
      try {
        const data: unknown = JSON.parse(text)
        if (typeof data === 'object' && data !== null && 'error' in data && typeof data.error === 'string') {
          message = data.error
        }
      } catch (error) {
        console.error('Unable to decode API error response', error)
      }
    }
    throw new APIError(response.status, message)
  }
  if (response.status === 204) return undefined as T
  return await response.json() as T
}

function showError(error: unknown) {
  console.error(error)
  ElMessage.error(error instanceof Error ? error.message : '操作失败')
}

async function refresh() {
  apps.value = await request<App[]>('/api/admin/apps')
}

async function login() {
  loading.value = true
  try {
    const result = await request<{ token: string }>('/api/auth/login', 'POST', {
      username: username.value,
      password: password.value,
    })
    token.value = result.token
    password.value = ''
    await refresh()
  } catch (error) {
    token.value = ''
    showError(error)
  } finally {
    loading.value = false
  }
}

function newApp() {
  editing.value = false
  form.value = { id: '', name: '', version: 0, domains: [{ url: '', enabled: true }] }
  dialog.value = true
}

function editApp(app: App) {
  editing.value = true
  form.value = { ...app, domains: app.domains.map(domain => ({ ...domain })) }
  dialog.value = true
}

function moveDomain(index: number, direction: number) {
  const target = index + direction
  if (target < 0 || target >= form.value.domains.length) return
  const domains = form.value.domains
  const current = domains[index]
  const other = domains[target]
  if (current && other) {
    domains[index] = other
    domains[target] = current
  }
}

async function save() {
  if (!form.value.id || !form.value.name || form.value.domains.some(domain => !domain.url)) {
    ElMessage.error('请填写应用标识、名称和所有域名')
    return
  }
  if (!form.value.domains.some(domain => domain.enabled)) {
    ElMessage.error('至少启用一个域名')
    return
  }
  loading.value = true
  try {
    const path = editing.value ? `/api/admin/apps/${encodeURIComponent(form.value.id)}` : '/api/admin/apps'
    await request<App>(path, editing.value ? 'PUT' : 'POST', form.value)
    dialog.value = false
    await refresh()
    ElMessage.success('保存成功')
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function remove(app: App) {
  try {
    await ElMessageBox.confirm(`删除“${app.name}”后，客户端将无法获取该应用的配置。`, '确认删除', {
      confirmButtonText: '删除',
      cancelButtonText: '取消',
      type: 'warning',
    })
    loading.value = true
    await request<void>(`/api/admin/apps/${encodeURIComponent(app.id)}?version=${app.version}`, 'DELETE')
    await refresh()
    ElMessage.success('已删除')
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') showError(error)
  } finally {
    loading.value = false
  }
}

async function refreshBuilds() {
  if (!buildApp.value) return
  buildLoading.value = true
  try {
    const base = `/api/admin/apps/${encodeURIComponent(buildApp.value.id)}/builds`
    const records = await request<Build[]>(base)
    buildRows.value = await Promise.all(records.map(async build => {
      if (build.runId === null) return { build, run: null }
      try {
        return await request<BuildView>(`${base}/${build.id}`)
      } catch (error) {
        return { build, run: null, error: error instanceof Error ? error.message : '状态查询失败' }
      }
    }))
  } catch (error) {
    showError(error)
  } finally {
    buildLoading.value = false
  }
}

async function openBuilds(app: App) {
  buildApp.value = app
  buildRows.value = []
  buildsDialog.value = true
  await refreshBuilds()
}

async function startBuild(platform: 'android' | 'ios') {
  if (!buildApp.value) return
  buildLoading.value = true
  try {
    await request<Build>(`/api/admin/apps/${encodeURIComponent(buildApp.value.id)}/builds`, 'POST', { platform })
    ElMessage.success('构建已提交')
  } catch (error) {
    showError(error)
  } finally {
    await refreshBuilds()
  }
}

function runLink(run: Run): string | undefined {
  try {
    const url = new URL(run.html_url)
    return url.protocol === 'https:' && url.hostname === 'github.com' ? url.href : undefined
  } catch {
    return undefined
  }
}
</script>

<template>
  <main class="page">
    <header class="header">
      <div>
        <h1>Zeta 管理后台</h1>
        <p>管理应用和域名配置</p>
      </div>
      <el-button v-if="token" @click="token = ''; apps = []">退出登录</el-button>
    </header>

    <el-card v-if="!token" class="login-card">
      <template #header>管理员登录</template>
      <el-form label-position="top" @submit.prevent="login">
        <el-form-item label="用户名">
          <el-input v-model="username" autocomplete="username" />
        </el-form-item>
        <el-form-item label="密码">
          <el-input v-model="password" type="password" show-password autocomplete="current-password" />
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="loading">登录</el-button>
      </el-form>
    </el-card>

    <section v-else>
      <div class="toolbar">
        <h2>应用列表</h2>
        <div>
          <el-button @click="refresh().catch(showError)">刷新</el-button>
          <el-button type="primary" @click="newApp">新建应用</el-button>
        </div>
      </div>
      <el-table :data="apps" v-loading="loading" empty-text="暂无应用">
        <el-table-column prop="name" label="名称" min-width="130" />
        <el-table-column prop="id" label="应用标识" min-width="190" />
        <el-table-column prop="version" label="配置版本" width="100" />
        <el-table-column label="启用的域名" min-width="240">
          <template #default="{ row }">
            <div v-for="domain in (row as App).domains.filter(item => item.enabled)" :key="domain.url">
              {{ domain.url }}
            </div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="200">
          <template #default="{ row }">
            <el-button link type="primary" @click="openBuilds(row as App)">构建</el-button>
            <el-button link type="primary" @click="editApp(row as App)">编辑</el-button>
            <el-button link type="danger" @click="remove(row as App)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <p class="hint">当前构建将首个启用的域名固定写入应用；修改域名后需重新构建。</p>
    </section>

    <el-dialog v-model="dialog" :title="editing ? '编辑应用' : '新建应用'" width="min(720px, 94vw)">
      <el-form label-position="top" @submit.prevent="save">
        <el-form-item label="应用标识">
          <el-input v-model="form.id" :disabled="editing" placeholder="com.example.app" />
        </el-form-item>
        <el-form-item label="应用名称">
          <el-input v-model="form.name" maxlength="80" />
        </el-form-item>
        <el-form-item label="域名（HTTPS，按优先级排列）">
          <div class="domains">
            <template v-for="(domain, index) in form.domains" :key="index">
              <div class="domain-row">
                <el-input v-model="domain.url" placeholder="https://example.com" />
                <el-switch v-model="domain.enabled" aria-label="启用域名" />
                <el-button :disabled="index === 0" @click="moveDomain(index, -1)">上移</el-button>
                <el-button :disabled="index === form.domains.length - 1" @click="moveDomain(index, 1)">下移</el-button>
                <el-button :disabled="form.domains.length === 1" type="danger" plain @click="form.domains.splice(index, 1)">删除</el-button>
              </div>
            </template>
            <el-button :disabled="form.domains.length >= 30" @click="form.domains.push({ url: '', enabled: true })">添加域名</el-button>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="loading" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="buildsDialog" :title="`构建记录：${buildApp?.name ?? ''}`" width="min(900px, 94vw)">
      <div class="toolbar">
        <div>
          <el-button type="primary" :disabled="buildLoading" @click="startBuild('android')">构建 Android APK</el-button>
          <el-button :disabled="buildLoading" @click="startBuild('ios')">构建 iOS IPA</el-button>
        </div>
        <el-button :disabled="buildLoading" @click="refreshBuilds">刷新状态</el-button>
      </div>
      <p class="hint">APK 为 debug 签名；IPA 未签名，不能直接安装。产物在 GitHub Actions 页面下载。</p>
      <el-table :data="buildRows" v-loading="buildLoading" empty-text="暂无构建记录">
        <el-table-column label="平台" width="110">
          <template #default="{ row }">{{ (row as BuildView).build.platform }}</template>
        </el-table-column>
        <el-table-column label="提交时间" min-width="180">
          <template #default="{ row }">{{ new Date((row as BuildView).build.createdAt).toLocaleString() }}</template>
        </el-table-column>
        <el-table-column label="状态" min-width="220">
          <template #default="{ row }">
            {{ (row as BuildView).error || ((row as BuildView).run ? `${(row as BuildView).run?.status} ${(row as BuildView).run?.conclusion || ''}` : '结果未知，请先检查 GitHub') }}
          </template>
        </el-table-column>
        <el-table-column label="产物" width="120">
          <template #default="{ row }">
            <a v-if="(row as BuildView).run && runLink((row as BuildView).run!)" :href="runLink((row as BuildView).run!)" target="_blank" rel="noopener noreferrer">GitHub Actions</a>
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>
  </main>
</template>
