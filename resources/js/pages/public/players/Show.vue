<script setup lang="ts">
import PlayerCard from '@/components/hockey/PlayerCard.vue';
import PlayerCardShareButton from '@/components/hockey/PlayerCardShareButton.vue';
import PublicMatchLayout from '@/layouts/PublicMatchLayout.vue';
import type { PlayerCardProp } from '@/types/hockey';
import { Head } from '@inertiajs/vue3';

defineOptions({ layout: PublicMatchLayout });

defineProps<{
    player: PlayerCardProp;
    team_colors: {
        primary_color: string;
        secondary_color: string;
    };
    period_label: string;
}>();
</script>

<template>
    <Head :title="`${player.name} #${player.jersey_number} — Hockey Game`" />

    <div
        class="mx-auto flex max-w-xl flex-col items-center py-2 sm:py-4"
        :style="{
            '--team-primary': team_colors.primary_color,
            '--team-secondary': team_colors.secondary_color,
        }"
    >
        <PlayerCard
            :player="player"
            :period-label="period_label"
            :primary-color="team_colors.primary_color"
            :secondary-color="team_colors.secondary_color"
        />

        <PlayerCardShareButton
            :player="player"
            :period-label="period_label"
            :primary-color="team_colors.primary_color"
            :secondary-color="team_colors.secondary_color"
        />
    </div>
</template>
