<template>
  <v-autocomplete
      v-model="names"
      v-model:search="search"
      :items="items"
      :loading="loading"
      :label="label"
      no-filter
      multiple
      chips
      closable-chips
      hide-details
      density="compact"
      variant="outlined">
    <template #item="{props: itemProps, item}">
      <v-list-item v-if="item.raw.onClick"
                   :title="item.title"
                   subtitle="Or refine your search"
                   base-color="info"
                   @click="item.raw.onClick"/>
      <v-list-item v-else v-bind="itemProps">
        <template #prepend="{isSelected}">
          <v-checkbox-btn :model-value="isSelected" density="compact"/>
        </template>
      </v-list-item>
    </template>
  </v-autocomplete>
</template>

<script setup>
import {useDevices} from '@/composables/devices.js';
import {computed, ref, watch} from 'vue';

const names = defineModel({type: Array, default: () => []}); // of string

const props = defineProps({
  // Only devices implementing this trait are listed.
  trait: {
    type: String,
    required: true,
  },
  // Titles for selected names, so chips read well even when the device isn't in the current search results.
  titles: {
    type: Object, // Record<string, string>
    default: () => ({}),
  },
  label: {
    type: String,
    default: 'Meters',
  },
});

const search = ref('');
const wantCount = ref(20);
watch(search, () => wantCount.value = 20);

const {items: devices, loading, hasMorePages} = useDevices(() => ({
  trait: props.trait,
  search: search.value?.trim() || undefined,
  wantCount: wantCount.value,
}));

const deviceTitle = (device) => device.metadata?.appearance?.title || device.name;

const items = computed(() => {
  const res = [];
  const seen = new Set();
  for (const device of devices.value) {
    const title = deviceTitle(device);
    seen.add(device.name);
    res.push({title, value: device.name, props: title === device.name ? {} : {subtitle: device.name}});
  }
  // keep selected devices as items, or v-autocomplete shows their names instead of their titles
  for (const name of names.value) {
    if (seen.has(name)) continue;
    res.push({title: props.titles[name] || name, value: name});
  }
  if (!loading.value && hasMorePages.value) {
    res.push({title: 'Load more...', value: '__more', onClick: () => wantCount.value += 20, props: {}});
  }
  return res;
});
</script>
