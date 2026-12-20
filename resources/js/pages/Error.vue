<script setup lang="ts">
import { isCsrfTokenMismatch } from '@/lib/matchQueue';
import { Head, Link } from '@inertiajs/vue3';
import { ArrowLeft } from 'lucide-vue-next';
import { computed } from 'vue';

const props = defineProps<{
    error: {
        status: number;
        message: string;
    };
}>();

defineOptions({
    layout: {
        title: 'Ops! Algo deu errado',
        description: 'Não foi possível concluir sua solicitação.',
    },
});

const copy = computed(() => {
    switch (props.error.status) {
        case 403:
            if (
                isCsrfTokenMismatch(
                    props.error.status,
                    undefined,
                    props.error.message,
                )
            ) {
                return {
                    title: 'Sessão expirada',
                    description:
                        'Sua sessão expirou. Recarregue a página e tente novamente.',
                };
            }
            return {
                title: 'Acesso negado',
                description:
                    props.error.message &&
                    props.error.message.trim().toLowerCase() !== 'forbidden'
                        ? props.error.message
                        : 'Você não tem permissão para acessar este recurso.',
            };
        case 404:
            return {
                title: 'Página não encontrada',
                description:
                    'O endereço que você tentou acessar não existe ou foi movido.',
            };
        case 429:
            return {
                title: 'Muitas tentativas',
                description:
                    'Aguarde alguns instantes antes de tentar novamente.',
            };
        case 503:
            return {
                title: 'Serviço indisponível',
                description:
                    'O aplicativo está em manutenção no momento. Tente novamente em instantes.',
            };
        default:
            return {
                title: 'Erro interno',
                description:
                    props.error.message ||
                    'Ocorreu um erro inesperado no servidor.',
            };
    }
});
</script>

<template>
    <Head :title="`${error.status} · ${copy.title}`" />
    <div class="space-y-4 text-center">
        <p
            class="inline-flex rounded-full border border-slate-200 bg-slate-100 px-3 py-1 font-display text-sm font-extrabold tracking-widest text-slate-700 uppercase dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
        >
            Erro {{ error.status }}
        </p>
        <h2 class="text-xl font-extrabold text-slate-950 dark:text-white">
            {{ copy.title }}
        </h2>
        <p class="text-sm leading-relaxed text-slate-600 dark:text-slate-300">
            {{ copy.description }}
        </p>
        <div class="pt-2">
            <Link
                href="/"
                class="inline-flex min-h-11 items-center justify-center gap-2 rounded-xl bg-emerald-700 px-5 text-sm font-bold text-white shadow-md shadow-emerald-900/20 transition-all hover:bg-emerald-600 active:scale-[0.98]"
            >
                <ArrowLeft class="size-4" />
                Voltar ao início
            </Link>
        </div>
    </div>
</template>
