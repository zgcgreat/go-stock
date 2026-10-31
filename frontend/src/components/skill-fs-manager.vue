<template>
  <n-space vertical>
    <n-space justify="space-between" align="center">
      <n-text depth="3" style="font-size: 12px">
        文件系统技能（skills/ 目录，Agent 实际加载的技能；启停/删除对下一次对话即时生效）
      </n-text>
      <n-button size="small" quaternary @click="loadSkills">刷新</n-button>
    </n-space>

    <n-data-table
      :columns="columns"
      :data="skills"
      :loading="loading"
      :row-key="row => row.dirName"
      :bordered="false"
      size="small"
    />

    <n-modal v-model:show="descModal.show" preset="dialog" title="修改技能描述" style="width: 560px">
      <n-input
        v-model:value="descModal.description"
        type="textarea"
        :autosize="{ minRows: 2, maxRows: 5 }"
        placeholder="技能描述（写入 SKILL.md frontmatter 的 description 字段，供 Agent 路由参考）"
      />
      <template #action>
        <n-button @click="descModal.show = false">取消</n-button>
        <n-button type="primary" :loading="descModal.saving" @click="submitDescription">保存</n-button>
      </template>
    </n-modal>
  </n-space>
</template>

<script setup>
import { computed, h, onMounted, ref } from 'vue'
import { NButton, NSpace, NTag, NText, useDialog, useMessage } from 'naive-ui'
import {
  DisableFilesystemSkill,
  EnableFilesystemSkill,
  DeleteFilesystemSkill,
  ListFilesystemSkills,
  UpdateFilesystemSkillDescription,
} from '../services/wails-bridge.js'

const message = useMessage()
const dialog = useDialog()
const loading = ref(false)
const skills = ref([])

async function loadSkills() {
  loading.value = true
  try {
    skills.value = (await ListFilesystemSkills()) || []
  } catch (e) {
    message.error('加载文件系统技能失败: ' + (e?.message || e))
  } finally {
    loading.value = false
  }
}

function confirmToggle(row) {
  const action = row.disabled ? EnableFilesystemSkill : DisableFilesystemSkill
  const verb = row.disabled ? '启用' : '停用'
  dialog.warning({
    title: `${verb}技能`,
    content: `确认${verb}技能「${row.name || row.dirName}」？${row.disabled ? '' : '停用后不再出现在 Agent 可用技能列表。'}`,
    positiveText: verb,
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        message.success(await action(row.dirName))
        await loadSkills()
      } catch (e) {
        message.error(e?.message || `${verb}失败`)
      }
    },
  })
}

function confirmDelete(row) {
  dialog.warning({
    title: '删除技能',
    content: `确认删除技能「${row.name || row.dirName}」？将移除整个技能目录（含全部文件），不可恢复。`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        message.success(await DeleteFilesystemSkill(row.dirName))
        await loadSkills()
      } catch (e) {
        message.error(e?.message || '删除失败')
      }
    },
  })
}

function openDescription(row) {
  descModal.dirName = row.dirName
  descModal.description = row.description || ''
  descModal.show = true
}

const descModal = ref({ show: false, dirName: '', description: '', saving: false })

async function submitDescription() {
  descModal.value.saving = true
  try {
    message.success(await UpdateFilesystemSkillDescription(descModal.value.dirName, descModal.value.description))
    descModal.value.show = false
    await loadSkills()
  } catch (e) {
    message.error(e?.message || '修改失败')
  } finally {
    descModal.value.saving = false
  }
}

const columns = computed(() => [
  {
    title: '技能',
    key: 'name',
    width: 200,
    render: (row) => h(NText, { strong: true }, () => row.name || row.dirName),
  },
  {
    title: '目录',
    key: 'dirName',
    width: 180,
    render: (row) => h(NText, { depth: 3, style: 'font-size:12px;font-family:monospace' }, () => row.dirName),
  },
  { title: '描述', key: 'description', ellipsis: { tooltip: true } },
  {
    title: '状态',
    key: 'disabled',
    width: 80,
    render: (row) =>
      h(NTag, { size: 'small', type: row.disabled ? 'warning' : 'success', round: true }, () =>
        row.disabled ? '已停用' : '启用中',
      ),
  },
  {
    title: '操作',
    key: 'actions',
    width: 220,
    render: (row) =>
      h(NSpace, { size: 4 }, () => [
        h(
          NButton,
          {
            size: 'tiny',
            type: row.disabled ? 'success' : 'warning',
            secondary: true,
            onClick: () => confirmToggle(row),
          },
          () => (row.disabled ? '启用' : '停用'),
        ),
        h(NButton, { size: 'tiny', secondary: true, onClick: () => openDescription(row) }, () => '描述'),
        h(
          NButton,
          { size: 'tiny', type: 'error', quaternary: true, onClick: () => confirmDelete(row) },
          () => '删除',
        ),
      ]),
  },
])

onMounted(loadSkills)
</script>
