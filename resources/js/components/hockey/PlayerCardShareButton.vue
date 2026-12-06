<script setup lang="ts">
import { useConfirm } from '@/composables/useConfirm';
import { useToast } from '@/composables/useToast';
import {
    canvasToBlob,
    copyTextToClipboard,
    cutCornerCardPath,
    downloadBlob,
    line,
    playerInitials,
    roundedRect,
} from '@/lib/canvasShare';
import type { PlayerCardProp, PlayerPublicLinkProp } from '@/types/hockey';
import { router } from '@inertiajs/vue3';
import {
    Copy,
    ExternalLink,
    Link2Off,
    RefreshCw,
    Share2,
} from 'lucide-vue-next';
import { computed, ref, watch } from 'vue';

const props = withDefaults(
    defineProps<{
        player: PlayerCardProp;
        periodLabel?: string;
        publicLink?: PlayerPublicLinkProp;
        manageable?: boolean;
        primaryColor?: string;
        secondaryColor?: string;
    }>(),
    {
        periodLabel: 'Tudo',
        manageable: false,
    },
);

const { confirm } = useConfirm();
const toast = useToast();
const busy = ref(false);

const currentLink = ref<PlayerPublicLinkProp>({
    enabled: props.publicLink?.enabled ?? false,
    url: props.publicLink?.url ?? null,
});

watch(
    () => props.publicLink,
    (next) => {
        if (next) {
            currentLink.value = {
                enabled: next.enabled,
                url: next.url,
            };
        }
    },
    { deep: true },
);

const formattedPointsPerGame = computed(() =>
    props.player.points_per_game === null
        ? '—'
        : props.player.points_per_game.toLocaleString('pt-BR', {
              minimumFractionDigits: 2,
              maximumFractionDigits: 2,
          }),
);

function csrfToken(): string {
    return (
        document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')
            ?.content ?? ''
    );
}

function resolveThemeColors(): { primary: string; secondary: string } {
    const styles =
        typeof window !== 'undefined'
            ? getComputedStyle(document.documentElement)
            : null;
    const primary =
        (
            props.primaryColor ||
            styles?.getPropertyValue('--team-primary') ||
            '#166534'
        ).trim() || '#166534';
    const secondary =
        (
            props.secondaryColor ||
            styles?.getPropertyValue('--team-secondary') ||
            '#f59e0b'
        ).trim() || '#f59e0b';

    return { primary, secondary };
}

function loadImage(url: string): Promise<HTMLImageElement | null> {
    return new Promise((resolve) => {
        const img = new Image();
        img.crossOrigin = 'anonymous';
        img.onload = () => resolve(img);
        img.onerror = () => resolve(null);
        img.src = url;
    });
}

function drawStarsString(level: number): string {
    const clamped = Math.max(0, Math.min(5, Number(level) || 0));
    const full = Math.floor(clamped);
    const half = clamped - full >= 0.5 ? '½' : '';
    return `${'★'.repeat(full)}${half} (${clamped.toLocaleString('pt-BR', {
        minimumFractionDigits: 1,
        maximumFractionDigits: 1,
    })})`;
}

async function renderCardCanvas(): Promise<Blob | null> {
    const canvas = document.createElement('canvas');
    canvas.width = 1080;
    canvas.height = 1350;
    const context = canvas.getContext('2d');
    if (!context) return null;

    const { primary, secondary } = resolveThemeColors();

    // Fundo externo escuro
    const bgGradient = context.createLinearGradient(0, 0, 1080, 1350);
    bgGradient.addColorStop(0, '#050811');
    bgGradient.addColorStop(1, '#0d1526');
    context.fillStyle = bgGradient;
    context.fillRect(0, 0, 1080, 1350);

    // Moldura metálica do cartão com cantos recortados
    const cardX = 90;
    const cardY = 75;
    const cardW = 900;
    const cardH = 1200;

    const borderGradient = context.createLinearGradient(
        cardX,
        cardY,
        cardX + cardW,
        cardY + cardH,
    );
    borderGradient.addColorStop(0, primary);
    borderGradient.addColorStop(0.36, '#f8fafc');
    borderGradient.addColorStop(0.68, secondary);
    borderGradient.addColorStop(1, primary);

    cutCornerCardPath(context, cardX, cardY, cardW, cardH, 52, 60);
    context.fillStyle = borderGradient;
    context.fill();

    // Superfície interna do cartão
    cutCornerCardPath(
        context,
        cardX + 8,
        cardY + 8,
        cardW - 16,
        cardH - 16,
        48,
        56,
    );
    const innerGradient = context.createLinearGradient(
        cardX,
        cardY,
        cardX + cardW,
        cardY + cardH,
    );
    innerGradient.addColorStop(0, '#0a0f1f');
    innerGradient.addColorStop(0.5, '#0f172a');
    innerGradient.addColorStop(1, '#070b16');
    context.fillStyle = innerGradient;
    context.fill();

    // Faixas laterais sutis com cores do time
    context.save();
    cutCornerCardPath(
        context,
        cardX + 8,
        cardY + 8,
        cardW - 16,
        cardH - 16,
        48,
        56,
    );
    context.clip();

    context.globalAlpha = 0.22;
    context.fillStyle = primary;
    context.beginPath();
    context.arc(cardX + 160, cardY + 180, 320, 0, Math.PI * 2);
    context.fill();

    context.fillStyle = secondary;
    context.beginPath();
    context.arc(cardX + cardW - 140, cardY + cardH - 200, 320, 0, Math.PI * 2);
    context.fill();
    context.globalAlpha = 1;

    // Cabeçalho do cartão
    context.textAlign = 'left';
    context.fillStyle = '#e2e8f0';
    context.font = '800 28px system-ui, sans-serif';
    context.fillText('HOCKEY GAME', cardX + 56, cardY + 72);

    context.textAlign = 'right';
    const headerRight = props.player.archived
        ? `ARQUIVADO · ${props.periodLabel.toUpperCase()}`
        : props.periodLabel.toUpperCase();
    context.fillStyle = props.player.archived ? '#fde68a' : '#cbd5e1';
    context.font = '700 24px system-ui, sans-serif';
    line(context, headerRight, cardX + cardW - 56, cardY + 72, 420, 34);

    context.fillStyle = 'rgba(255,255,255,0.12)';
    context.fillRect(cardX + 56, cardY + 98, cardW - 112, 2);

    // Coluna esquerda superior: Nota geral (PTS/J), #camisa e estrelas
    roundedRect(context, cardX + 56, cardY + 135, 290, 340, 28);
    context.fillStyle = 'rgba(255,255,255,0.05)';
    context.fill();

    context.textAlign = 'center';
    context.fillStyle = '#ffffff';
    context.font = '900 92px system-ui, sans-serif';
    context.fillText(formattedPointsPerGame.value, cardX + 201, cardY + 245);

    context.fillStyle = secondary;
    context.font = '800 26px system-ui, sans-serif';
    context.fillText('PTS/J', cardX + 201, cardY + 286);

    context.fillStyle = 'rgba(255,255,255,0.2)';
    context.fillRect(cardX + 131, cardY + 310, 140, 2);

    context.fillStyle = '#f8fafc';
    context.font = '800 52px system-ui, sans-serif';
    context.fillText(
        `#${props.player.jersey_number}`,
        cardX + 201,
        cardY + 372,
    );

    context.fillStyle = '#fbbf24';
    context.font = '700 26px system-ui, sans-serif';
    context.fillText(
        drawStarsString(Number(props.player.level)),
        cardX + 201,
        cardY + 428,
    );

    // Retrato do jogador (foto ou iniciais grandes)
    const avatarX = cardX + 430;
    const avatarY = cardY + 145;
    const avatarSize = 320;

    roundedRect(
        context,
        avatarX - 6,
        avatarY - 6,
        avatarSize + 12,
        avatarSize + 12,
        36,
    );
    context.fillStyle = borderGradient;
    context.fill();

    const loadedPhoto = props.player.photo_url
        ? await loadImage(props.player.photo_url)
        : null;

    context.save();
    roundedRect(context, avatarX, avatarY, avatarSize, avatarSize, 32);
    context.clip();

    if (loadedPhoto) {
        context.drawImage(
            loadedPhoto,
            avatarX,
            avatarY,
            avatarSize,
            avatarSize,
        );
    } else {
        const avatarGrad = context.createLinearGradient(
            avatarX,
            avatarY,
            avatarX + avatarSize,
            avatarY + avatarSize,
        );
        avatarGrad.addColorStop(0, primary);
        avatarGrad.addColorStop(1, '#1e293b');
        context.fillStyle = avatarGrad;
        context.fillRect(avatarX, avatarY, avatarSize, avatarSize);

        context.fillStyle = '#ffffff';
        context.font = '900 120px system-ui, sans-serif';
        context.textAlign = 'center';
        context.fillText(
            playerInitials(props.player.name),
            avatarX + avatarSize / 2,
            avatarY + 202,
        );
    }
    context.restore();

    // Faixa do nome do jogador
    const nameY = cardY + 525;
    context.fillStyle = primary;
    context.fillRect(cardX + 56, nameY, cardW - 112, 4);
    context.fillStyle = 'rgba(255,255,255,0.05)';
    context.fillRect(cardX + 56, nameY + 4, cardW - 112, 96);
    context.fillStyle = secondary;
    context.fillRect(cardX + 56, nameY + 100, cardW - 112, 4);

    context.textAlign = 'center';
    context.fillStyle = '#ffffff';
    context.font = '900 54px system-ui, sans-serif';
    line(
        context,
        props.player.name.toLocaleUpperCase('pt-BR'),
        cardX + cardW / 2,
        nameY + 70,
        cardW - 150,
        24,
    );

    // Atributos em duas colunas estilo "90 PAC"
    const attrStartY = cardY + 715;
    const rowStep = 98;
    const leftAttrs = [
        { value: String(props.player.games), code: 'JOG' },
        { value: String(props.player.goals), code: 'GOL' },
        { value: String(props.player.assists), code: 'AST' },
    ];
    const rightAttrs = [
        { value: String(props.player.points), code: 'PTS' },
        {
            value: `${props.player.frequency.toLocaleString('pt-BR')}%`,
            code: 'FRQ',
        },
    ];

    context.fillStyle = 'rgba(255,255,255,0.16)';
    context.fillRect(cardX + cardW / 2 - 1, attrStartY - 52, 2, 260);

    leftAttrs.forEach((attr, index) => {
        const y = attrStartY + index * rowStep;
        context.textAlign = 'left';
        context.fillStyle = '#ffffff';
        context.font = '900 62px system-ui, sans-serif';
        context.fillText(attr.value, cardX + 95, y);

        context.textAlign = 'right';
        context.fillStyle = '#cbd5e1';
        context.font = '800 32px system-ui, sans-serif';
        context.fillText(attr.code, cardX + cardW / 2 - 48, y - 6);
    });

    rightAttrs.forEach((attr, index) => {
        const y = attrStartY + index * rowStep;
        context.textAlign = 'left';
        context.fillStyle = '#ffffff';
        context.font = '900 62px system-ui, sans-serif';
        context.fillText(attr.value, cardX + cardW / 2 + 48, y);

        context.textAlign = 'right';
        context.fillStyle = '#cbd5e1';
        context.font = '800 32px system-ui, sans-serif';
        context.fillText(attr.code, cardX + cardW - 95, y - 6);
    });

    // Rodapé do cartão
    const footerY = cardY + 1045;
    context.fillStyle = 'rgba(255,255,255,0.12)';
    context.fillRect(cardX + 56, footerY, cardW - 112, 2);

    const lastMatchText = props.player.last_match_at
        ? `ÚLT · Última: ${props.player.last_match_at}`
        : 'ÚLT · Sem partidas no período';
    context.textAlign = 'left';
    context.fillStyle = '#cbd5e1';
    context.font = '700 24px system-ui, sans-serif';
    line(context, lastMatchText, cardX + 56, footerY + 52, 540, 38);

    context.textAlign = 'right';
    context.fillStyle = '#94a3b8';
    context.font = '800 22px system-ui, sans-serif';
    context.fillText('HOCKEY GAME', cardX + cardW - 56, footerY + 52);

    context.restore();

    return canvasToBlob(canvas);
}

async function ensurePublicLink(): Promise<string | null> {
    if (currentLink.value.enabled && currentLink.value.url) {
        return currentLink.value.url;
    }

    if (!props.manageable || !props.player.id) {
        return typeof window !== 'undefined' ? window.location.href : null;
    }

    try {
        const response = await fetch(
            `/jogadores/${props.player.id}/link-publico`,
            {
                method: 'POST',
                credentials: 'same-origin',
                headers: {
                    Accept: 'application/json',
                    'Content-Type': 'application/json',
                    'X-Requested-With': 'XMLHttpRequest',
                    'X-CSRF-TOKEN': csrfToken(),
                },
                body: JSON.stringify({}),
            },
        );

        if (!response.ok) return null;

        const data = (await response.json()) as {
            enabled?: boolean;
            url?: string | null;
        };

        if (data.url) {
            currentLink.value = {
                enabled: Boolean(data.enabled ?? true),
                url: data.url,
            };
            return data.url;
        }
    } catch {
        return null;
    }

    return null;
}

async function shareCard() {
    if (busy.value) return;
    busy.value = true;

    try {
        const [blob, publicUrl] = await Promise.all([
            renderCardCanvas(),
            ensurePublicLink(),
        ]);

        if (!blob) {
            toast.error('Não foi possível gerar a imagem do cartão.');
            return;
        }

        const slug = props.player.name
            .normalize('NFD')
            .replace(/[\u0300-\u036f]/g, '')
            .toLowerCase()
            .replace(/[^a-z0-9]+/g, '-')
            .replace(/^-|-$/g, '');
        const filename = `cartao-${slug || 'jogador'}-hockey-game.png`;
        const file = new File([blob], filename, { type: 'image/png' });
        const shareUrl =
            publicUrl ??
            (typeof window !== 'undefined' ? window.location.href : '');
        const title = `${props.player.name} #${props.player.jersey_number} — Hockey Game`;

        if (navigator.share && navigator.canShare?.({ files: [file] })) {
            const fullShareData: ShareData = {
                files: [file],
                title,
                text: shareUrl ? `${title}\n${shareUrl}` : title,
                ...(shareUrl ? { url: shareUrl } : {}),
            };
            const sharePayload: ShareData = navigator.canShare(fullShareData)
                ? fullShareData
                : {
                      files: [file],
                      title,
                      text: shareUrl ? `${title}\n${shareUrl}` : title,
                  };

            try {
                await navigator.share(sharePayload);
                return;
            } catch (error) {
                if ((error as DOMException).name === 'AbortError') return;
            }
        }

        downloadBlob(blob, filename);
        const copied = shareUrl ? await copyTextToClipboard(shareUrl) : false;
        if (copied) {
            toast.success('Link copiado e imagem do cartão baixada.');
        } else {
            toast.success('Imagem do cartão baixada.');
        }
    } finally {
        busy.value = false;
    }
}

async function copyPublicLink() {
    const url =
        currentLink.value.url ??
        (!props.manageable && typeof window !== 'undefined'
            ? window.location.href
            : null);
    if (!url) return;

    const copied = await copyTextToClipboard(url);
    if (copied) {
        toast.success('Link copiado!');
    }
}

async function regeneratePublicLink() {
    if (!props.manageable || !props.player.id) return;

    const accepted = await confirm({
        title: 'Gerar um novo link público?',
        message:
            'O endereço atual do cartão vai parar de funcionar imediatamente para quem já o salvou.',
        confirmLabel: 'Gerar novo link',
        variant: 'primary',
    });
    if (!accepted) return;

    router.post(
        `/jogadores/${props.player.id}/link-publico/regenerar`,
        {},
        {
            preserveScroll: true,
            onSuccess: (page) => {
                const next = (
                    page.props as { public_link?: PlayerPublicLinkProp }
                ).public_link;
                if (next) {
                    currentLink.value = {
                        enabled: next.enabled,
                        url: next.url,
                    };
                }
            },
        },
    );
}

async function disablePublicLink() {
    if (!props.manageable || !props.player.id) return;

    const accepted = await confirm({
        title: 'Desativar link público?',
        message:
            'Quem tiver o endereço não poderá mais visualizar o cartão do jogador até você compartilhar novamente.',
        confirmLabel: 'Desativar link',
        variant: 'danger',
    });
    if (!accepted) return;

    router.delete(`/jogadores/${props.player.id}/link-publico`, {
        preserveScroll: true,
        onSuccess: (page) => {
            const next = (
                page.props as { public_link?: PlayerPublicLinkProp }
            ).public_link;
            currentLink.value = {
                enabled: next?.enabled ?? false,
                url: next?.url ?? null,
            };
        },
    });
}
</script>

<template>
    <div class="mx-auto mt-3 w-full max-w-[400px]">
        <div class="flex flex-wrap items-center justify-center gap-2">
            <button
                type="button"
                :disabled="busy"
                class="inline-flex min-h-10 items-center justify-center gap-2 rounded-xl bg-[var(--team-primary)] px-4 text-xs font-extrabold text-white shadow-sm transition hover:brightness-110 disabled:opacity-60"
                data-test="share-player-card-button"
                @click="shareCard"
            >
                <Share2 class="size-4" />
                {{ busy ? 'Preparando cartão…' : 'Compartilhar cartão' }}
            </button>

            <button
                v-if="!manageable"
                type="button"
                class="inline-flex min-h-10 items-center justify-center gap-1.5 rounded-xl border border-slate-300 bg-white px-3.5 text-xs font-bold text-slate-700 transition hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
                data-test="copy-public-player-link-button"
                @click="copyPublicLink"
            >
                <Copy class="size-3.5" />
                Copiar link
            </button>
        </div>

        <div
            v-if="manageable && currentLink.enabled && currentLink.url"
            class="surface-card mt-3 rounded-2xl p-2.5"
            data-test="player-public-link-controls"
        >
            <div class="flex items-center gap-1.5">
                <input
                    :value="currentLink.url"
                    readonly
                    aria-label="URL pública do cartão do jogador"
                    class="min-h-9 min-w-0 flex-1 rounded-xl border border-slate-200 bg-slate-50 px-2.5 text-xs text-slate-700 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-200"
                />
                <button
                    type="button"
                    class="inline-flex min-h-9 items-center gap-1 rounded-xl border border-slate-200 px-2.5 text-xs font-bold text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-200 dark:hover:bg-slate-800"
                    title="Copiar link público"
                    @click="copyPublicLink"
                >
                    <Copy class="size-3.5" />
                    Copiar
                </button>
                <a
                    :href="currentLink.url"
                    target="_blank"
                    rel="noopener"
                    class="inline-flex min-h-9 items-center gap-1 rounded-xl border border-slate-200 px-2.5 text-xs font-bold text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-200 dark:hover:bg-slate-800"
                    title="Abrir cartão público"
                >
                    <ExternalLink class="size-3.5" />
                    Abrir
                </a>
            </div>

            <div class="mt-2 flex flex-wrap items-center justify-end gap-2">
                <button
                    type="button"
                    class="inline-flex min-h-8 items-center gap-1 rounded-lg border border-amber-300 px-2.5 text-[11px] font-bold text-amber-800 hover:bg-amber-50 dark:border-amber-700 dark:text-amber-300 dark:hover:bg-amber-950/30"
                    @click="regeneratePublicLink"
                >
                    <RefreshCw class="size-3" />
                    Gerar novo link
                </button>
                <button
                    type="button"
                    class="inline-flex min-h-8 items-center gap-1 rounded-lg border border-red-200 px-2.5 text-[11px] font-bold text-red-700 hover:bg-red-50 dark:border-red-900 dark:text-red-300 dark:hover:bg-red-950/30"
                    @click="disablePublicLink"
                >
                    <Link2Off class="size-3" />
                    Desativar link
                </button>
            </div>
        </div>
    </div>
</template>
