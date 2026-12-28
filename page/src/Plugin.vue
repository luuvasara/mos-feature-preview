<template>
  <v-container class="pa-0">
    <v-alert v-if="error" type="error" class="mb-4" closable @click:close="error = ''">{{ error }}</v-alert>
    <v-alert v-if="message" type="info" class="mb-4" closable @click:close="message = ''">{{ message }}</v-alert>

    <v-alert v-if="state && state.applied" type="warning" variant="tonal" class="mb-4">
      This system runs changed MOS files. If something is wrong, switch this off and try again: if the fault is gone, or
      you are not sure, report it <a :href="issues" target="_blank" rel="noopener noreferrer">to Feature Preview</a>, not
      to MOS. "Copy report" below gives the facts to send along.
    </v-alert>

    <v-card v-if="state" class="mb-4">
      <v-card-title>MOS with our proposed changes, before they are merged</v-card-title>
      <v-card-text>
        <p class="mb-4">Changes we propose for MOS, on MOS {{ state.made_for }}. Not made or endorsed by MOS.</p>
        <v-alert v-if="state.unfit" type="warning" variant="tonal" class="mb-2">{{ state.unfit }}</v-alert>
        <v-alert v-if="state.off_file" type="info" variant="tonal" class="mb-2">
          The off file {{ state.off_file }} exists on the boot stick, so this stays off. Delete it to switch on.</v-alert>
        <v-alert v-if="state.blocked" type="error" variant="tonal" class="mb-2">
          {{ state.blocked }}. Plain MOS stays until you switch on again.</v-alert>
        <v-alert v-if="state.driver" :type="state.incomplete ? 'error' : 'info'" variant="tonal" class="mb-2">
          {{ state.driver }}</v-alert>

        <v-row no-gutters align="center" class="mb-2">
          <v-col cols="12" md="3"><label for="fp-switch">Use the changes</label></v-col>
          <v-col cols="12" md="9">
            <v-switch id="fp-switch" v-model="wanted" color="primary" hide-details :label="wanted ? 'On' : 'Off'"
              :disabled="busy || (!state.applied && !!(state.unfit || state.off_file))">
              <template #append><Help text="Off (default): MOS as released. On: the changes listed below, all together. It is never switched on by itself." /></template>
            </v-switch>
          </v-col>
        </v-row>
        <v-row no-gutters class="mb-2">
          <v-col cols="12" md="3">On the system now</v-col>
          <v-col cols="12" md="9">{{ state.applied ? 'the changes' : 'MOS as released' }} (running MOS {{ state.mos }})</v-col>
        </v-row>
        <v-row v-if="level" no-gutters class="mb-2">
          <v-col cols="12" md="3">What it adds</v-col>
          <v-col cols="12" md="9"><ul class="ml-4"><li v-for="line in level.adds" :key="line">{{ line }}</li></ul></v-col>
        </v-row>
        <v-row v-if="level" no-gutters class="mb-2">
          <v-col cols="12" md="3">Switching off again
            <Help text="Read this before you switch on: some things stay as they are when the released files come back." /></v-col>
          <v-col cols="12" md="9"><ul class="ml-4"><li v-for="line in level.going_back" :key="line">{{ line }}</li></ul></v-col>
        </v-row>
        <v-row no-gutters class="mb-2">
          <v-col cols="12" md="3">Without this page
            <Help text="For a system whose web page or network does not answer. The file is looked for at each start." /></v-col>
          <v-col cols="12" md="9">Make an empty file named feature-preview.off in the top folder of the boot stick, on any
            computer, and start the server again.</v-col>
        </v-row>
        <v-row v-if="state.settings_copy" no-gutters class="mb-2">
          <v-col cols="12" md="3">Copy of your settings
            <Help text="Taken before the first switch-on, once per MOS release. Nothing restores it by itself." /></v-col>
          <v-col cols="12" md="9">{{ state.settings_copy }} on the boot stick. It holds passwords and keys.</v-col>
        </v-row>

        <template v-if="shownGuards.length">
          <v-alert v-for="g in shownGuards" :key="g.text" :type="g.refused ? 'error' : 'warning'" variant="tonal" class="mb-2">
            {{ g.text }}</v-alert>
          <v-checkbox v-if="!shownGuards.some((g) => g.refused)" v-model="confirmed" label="I have read this" hide-details />
        </template>

        <v-btn class="mr-2 mt-2" color="primary" :loading="busy" :disabled="busy || !canApply(state, wanted, confirmed)"
          @click="apply">Apply</v-btn>
        <Help text="Replaces files and restarts the MOS API. This page is unreachable for up to two minutes; containers and shares keep running. Reload the browser page afterwards. The parity driver changes at the next restart of the server. If the API does not answer, the released files are put back." />
      </v-card-text>
    </v-card>

    <v-card v-if="state" class="mb-4">
      <v-card-title>The changes ({{ state.changes.length }})</v-card-title>
      <v-card-text>
        <p class="mb-2 text-medium-emphasis">All of them together or none. "Saves" marks a change that stores something
          plain MOS cannot read or ignores.</p>
        <ul class="ml-4" style="max-height: 320px; overflow: auto">
          <li v-for="c in state.changes" :key="c.id">{{ c.what }} ({{ c.id }})
            <strong v-if="c.saves">- saves: {{ c.saves }}</strong></li>
        </ul>
      </v-card-text>
    </v-card>

    <v-card v-if="state">
      <v-card-title>Changed files ({{ state.changed_files.length }})</v-card-title>
      <v-card-text>
        <p class="mb-2 text-medium-emphasis">Each was checked against the released file before it was replaced.</p>
        <v-btn class="mb-2" @click="showReport">Copy report</v-btn>
        <Help text="Versions, state, the list of changes and changed files, to put into a fault report. It holds no names of your disks, pools or users." />
        <pre v-if="text" style="white-space: pre-wrap; overflow-wrap: anywhere">{{ text }}</pre>
        <ul v-else class="ml-4" style="max-height: 240px; overflow: auto; overflow-wrap: anywhere">
          <li v-for="f in state.changed_files" :key="f">{{ f }}</li>
        </ul>
      </v-card-text>
    </v-card>
  </v-container>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue';
import { choose, report, status } from './api.js';
import { canApply, guards, on } from './state.js';
import Help from './Help.vue';

const issues = 'https://github.com/luuvasara/mos-feature-preview/issues';
const state = ref(null);
const wanted = ref(false);
const confirmed = ref(false);
const busy = ref(false);
const error = ref('');
const message = ref('');
const text = ref('');

const level = computed(() => state.value?.levels?.[0]);
const shownGuards = computed(() => (state.value ? guards(state.value, wanted.value) : []));

watch(wanted, () => { confirmed.value = false; });

async function load() {
  state.value = await status();
  wanted.value = on(state.value);
}

async function apply() {
  busy.value = true;
  error.value = '';
  try {
    message.value = await choose(wanted.value ? 1 : 0, confirmed.value);
    await load();
  } catch (e) {
    error.value = e.message;
  }
  busy.value = false;
}

async function showReport() {
  try {
    text.value = await report();
  } catch (e) {
    error.value = e.message;
    return;
  }
  // Browsers allow copying only on https or localhost; the text is shown either way
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text.value);
      message.value = 'Report copied.';
      return;
    } catch {
      // refused by the browser: the text is below
    }
  }
  message.value = 'Select the text below and copy it.';
}

onMounted(() => load().catch((e) => { error.value = e.message; }));
</script>
