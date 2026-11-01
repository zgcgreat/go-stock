<template>
  <n-card :bordered="false" style="min-height: calc(100vh - 140px)">
    <n-tabs type="line" animated v-model:value="activeTab">
      <n-tab-pane name="db" tab="模板技能">
        <SkillManager />
      </n-tab-pane>
      <n-tab-pane name="fs" tab="文件系统技能">
        <SkillFsManager />
      </n-tab-pane>
      <n-tab-pane name="plaza" tab="技能广场">
        <SkillPlaza />
      </n-tab-pane>
    </n-tabs>
  </n-card>
</template>

<script setup>
import { ref } from 'vue'
import SkillManager from './skill-manager.vue'
import SkillFsManager from './skill-fs-manager.vue'
import SkillPlaza from './skillPlaza.vue'

const activeTab = ref('db')
</script>
