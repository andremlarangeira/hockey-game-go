<script setup lang="ts">
import PlayerPhoto from '@/components/hockey/PlayerPhoto.vue';
import StarRating from '@/components/hockey/StarRating.vue';
import type { PlayerCardProp } from '@/types/hockey';
import { Archive, Shield } from 'lucide-vue-next';
import { computed } from 'vue';

const props = withDefaults(
    defineProps<{
        player: PlayerCardProp;
        periodLabel?: string;
        primaryColor?: string;
        secondaryColor?: string;
    }>(),
    {
        periodLabel: 'Tudo',
    },
);

const formattedPointsPerGame = computed(() =>
    props.player.points_per_game === null
        ? '—'
        : props.player.points_per_game.toLocaleString('pt-BR', {
              minimumFractionDigits: 2,
              maximumFractionDigits: 2,
          }),
);

const formattedFrequency = computed(
    () => `${props.player.frequency.toLocaleString('pt-BR')}%`,
);

const leftAttributes = computed(() => [
    { code: 'JOG', label: 'Jogos', value: String(props.player.games) },
    { code: 'GOL', label: 'Gols', value: String(props.player.goals) },
    { code: 'AST', label: 'Assistências', value: String(props.player.assists) },
]);

const rightAttributes = computed(() => [
    { code: 'PTS', label: 'Pontos', value: String(props.player.points) },
    {
        code: 'FRQ',
        label: 'Frequência no período',
        value: formattedFrequency.value,
    },
]);

const cardVariables = computed(() => ({
    '--card-primary': props.primaryColor || 'var(--team-primary)',
    '--card-secondary': props.secondaryColor || 'var(--team-secondary)',
}));
</script>

<template>
    <article
        class="player-fut-frame relative mx-auto w-full max-w-[340px] p-[2.5px] text-white shadow-2xl sm:max-w-[400px]"
        :style="cardVariables"
        data-test="player-trading-card"
    >
        <div
            class="player-fut-inner relative overflow-hidden bg-slate-950 px-5 pt-4 pb-4 sm:px-6 sm:pt-5 sm:pb-5"
        >
            <!-- Brilho / reflexo metálico sutil -->
            <div
                class="pointer-events-none absolute inset-0"
                :style="{
                    background: `
                        radial-gradient(circle at 14% 16%, color-mix(in srgb, var(--card-primary) 42%, transparent), transparent 54%),
                        radial-gradient(circle at 86% 82%, color-mix(in srgb, var(--card-secondary) 32%, transparent), transparent 52%),
                        linear-gradient(128deg, rgba(255, 255, 255, 0.03) 0%, rgba(255, 255, 255, 0.09) 46%, rgba(255, 255, 255, 0) 64%)
                    `,
                }"
            />
            <div
                class="pointer-events-none absolute inset-[6px] border border-white/10"
                style="
                    clip-path: polygon(
                        18px 0,
                        calc(100% - 18px) 0,
                        100% 18px,
                        100% calc(100% - 22px),
                        calc(100% - 22px) 100%,
                        22px 100%,
                        0 calc(100% - 22px),
                        0 18px
                    );
                "
            />

            <!-- Topo: marca discreta, período e selo Arquivado -->
            <header
                class="relative z-10 flex flex-wrap items-center justify-between gap-2 border-b border-white/10 pb-2.5"
            >
                <span
                    class="inline-flex items-center gap-1.5 text-[10px] font-black tracking-[0.2em] text-slate-300 uppercase"
                >
                    <Shield
                        class="size-3.5 text-[var(--card-secondary)]"
                        aria-hidden="true"
                    />
                    Hockey Game
                </span>

                <div class="flex flex-wrap items-center gap-1.5">
                    <span
                        v-if="player.archived"
                        class="inline-flex items-center gap-1 rounded-full border border-amber-400/40 bg-amber-500/20 px-2.5 py-0.5 text-[10px] font-extrabold tracking-wide text-amber-200 uppercase"
                        data-test="player-card-archived-badge"
                    >
                        <Archive class="size-3" />
                        Arquivado
                    </span>
                    <span
                        class="rounded-full border border-white/15 bg-white/10 px-2.5 py-0.5 text-[10px] font-extrabold tracking-wide text-slate-200"
                        data-test="player-card-period-label"
                    >
                        {{ periodLabel }}
                    </span>
                </div>
            </header>

            <!-- Corpo superior estilo FUT: nota geral no canto superior esquerdo + foto/iniciais grandes -->
            <div
                class="relative z-10 mt-4 grid grid-cols-[auto_1fr] items-center gap-4 sm:gap-5"
            >
                <div
                    class="flex flex-col items-center rounded-2xl border border-white/10 bg-white/[0.04] px-3.5 py-3 text-center shadow-inner"
                >
                    <strong
                        class="font-display text-4xl leading-none font-black tracking-tight text-white tabular-nums sm:text-5xl"
                        data-test="player-card-overall-value"
                    >
                        {{ formattedPointsPerGame }}
                    </strong>
                    <span
                        class="mt-1 text-[11px] font-black tracking-[0.18em] text-[var(--card-secondary)] uppercase"
                        data-test="player-card-overall-label"
                    >
                        PTS/J
                    </span>
                    <span
                        class="my-2 h-px w-10 bg-gradient-to-r from-transparent via-white/30 to-transparent"
                    />
                    <span
                        class="font-display text-2xl leading-none font-extrabold text-slate-100 tabular-nums"
                        data-test="player-card-jersey"
                    >
                        #{{ player.jersey_number }}
                    </span>
                    <div class="mt-2" data-test="player-card-stars">
                        <StarRating
                            :model-value="Number(player.level)"
                            readonly
                            compact
                        />
                    </div>
                </div>

                <div class="flex flex-col items-center justify-center">
                    <div
                        class="relative rounded-2xl p-1 shadow-xl"
                        :style="{
                            background:
                                'linear-gradient(135deg, var(--card-primary), var(--card-secondary))',
                        }"
                    >
                        <PlayerPhoto
                            :player="player"
                            size="size-28 text-3xl sm:size-32 sm:text-4xl !rounded-xl !border-0"
                        />
                    </div>
                </div>
            </div>

            <!-- Faixa metálica com nome em destaque -->
            <div class="relative z-10 mt-4">
                <div
                    class="h-[2px] w-full"
                    :style="{
                        background:
                            'linear-gradient(90deg, transparent, var(--card-primary), var(--card-secondary), transparent)',
                    }"
                />
                <div class="bg-white/[0.04] px-3 py-2.5 text-center">
                    <h1
                        class="truncate font-display text-2xl leading-tight font-black tracking-wider text-white uppercase sm:text-3xl"
                        data-test="player-card-name"
                    >
                        {{ player.name }}
                    </h1>
                </div>
                <div
                    class="h-[2px] w-full"
                    :style="{
                        background:
                            'linear-gradient(90deg, transparent, var(--card-secondary), var(--card-primary), transparent)',
                    }"
                />
            </div>

            <!-- Atributos em duas colunas estilo "90 PAC" -->
            <div
                class="relative z-10 mt-3.5 grid grid-cols-2 gap-4 px-2 py-1 sm:px-4"
                data-test="player-card-attributes"
            >
                <div
                    class="pointer-events-none absolute inset-y-1 left-1/2 w-px -translate-x-1/2 bg-gradient-to-b from-transparent via-white/20 to-transparent"
                />

                <dl class="space-y-2">
                    <div
                        v-for="attr in leftAttributes"
                        :key="attr.code"
                        class="flex items-baseline justify-between gap-2 pr-2"
                        :title="attr.label"
                    >
                        <dd
                            class="font-display text-2xl leading-none font-black text-white tabular-nums sm:text-3xl"
                        >
                            {{ attr.value }}
                        </dd>
                        <dt
                            class="text-xs font-extrabold tracking-widest text-slate-300 uppercase"
                        >
                            {{ attr.code }}
                        </dt>
                    </div>
                </dl>

                <dl class="space-y-2">
                    <div
                        v-for="attr in rightAttributes"
                        :key="attr.code"
                        class="flex items-baseline justify-between gap-2 pl-2"
                        :title="attr.label"
                    >
                        <dd
                            class="font-display text-2xl leading-none font-black text-white tabular-nums sm:text-3xl"
                        >
                            {{ attr.value }}
                        </dd>
                        <dt
                            class="text-xs font-extrabold tracking-widest text-slate-300 uppercase"
                        >
                            {{ attr.code }}
                        </dt>
                    </div>
                </dl>
            </div>

            <!-- Rodapé do cartão: ÚLT (última partida) e assinatura Hockey Game -->
            <footer
                class="relative z-10 mt-3.5 flex flex-wrap items-center justify-between gap-2 border-t border-white/10 pt-2.5 text-[11px] text-slate-300"
            >
                <div class="flex min-w-0 items-center gap-1.5">
                    <span
                        class="rounded bg-white/10 px-1.5 py-0.5 text-[10px] font-black tracking-wider text-[var(--card-secondary)] uppercase"
                    >
                        ÚLT
                    </span>
                    <span
                        class="truncate font-semibold text-slate-300"
                        data-test="player-card-last-match"
                    >
                        {{
                            player.last_match_at
                                ? `Última: ${player.last_match_at}`
                                : 'Sem partidas no período'
                        }}
                    </span>
                </div>
                <span
                    class="text-[10px] font-extrabold tracking-widest text-slate-400 uppercase"
                >
                    Hockey Game
                </span>
            </footer>
        </div>
    </article>
</template>

<style scoped>
.player-fut-frame {
    background: linear-gradient(
        135deg,
        var(--card-primary),
        rgba(255, 255, 255, 0.55) 36%,
        var(--card-secondary) 68%,
        var(--card-primary) 100%
    );
    clip-path: polygon(
        22px 0,
        calc(100% - 22px) 0,
        100% 22px,
        100% calc(100% - 26px),
        calc(100% - 26px) 100%,
        26px 100%,
        0 calc(100% - 26px),
        0 22px
    );
}

.player-fut-inner {
    clip-path: polygon(
        20px 0,
        calc(100% - 20px) 0,
        100% 20px,
        100% calc(100% - 24px),
        calc(100% - 24px) 100%,
        24px 100%,
        0 calc(100% - 24px),
        0 20px
    );
}
</style>
