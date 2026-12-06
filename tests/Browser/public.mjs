import { chromium } from '@playwright/test';
import assert from 'node:assert/strict';
import { resolveChromePath } from './chromePath.mjs';

const base = process.env.APP_URL || 'http://127.0.0.1:8000';
const demoEmail = process.env.HOCKEY_DEMO_EMAIL || 'demo@naquadra.test';
const demoPassword = process.env.HOCKEY_DEMO_PASSWORD;
if (!demoPassword) {
    throw new Error(
        'Defina HOCKEY_DEMO_PASSWORD com a senha da conta demo antes de rodar o teste E2E.',
    );
}

const browser = await chromium.launch({
    executablePath: resolveChromePath(),
    headless: true,
    args: ['--no-sandbox'],
});

try {
    const ownerContext = await browser.newContext({
        viewport: { width: 390, height: 844 },
    });
    const guestContext = await browser.newContext({
        viewport: { width: 390, height: 844 },
    });

    const ownerPage = await ownerContext.newPage();
    const guestPage = await guestContext.newPage();
    ownerPage.setDefaultTimeout(8000);
    guestPage.setDefaultTimeout(8000);

    const ownerPageErrors = [];
    const ownerConsoleErrors = [];
    const guestPageErrors = [];
    const guestConsoleErrors = [];

    ownerPage.on('pageerror', (err) => ownerPageErrors.push(err.message));
    ownerPage.on('console', (msg) => {
        if (msg.type() === 'error') {
            ownerConsoleErrors.push(msg.text());
        }
    });

    guestPage.on('pageerror', (err) => guestPageErrors.push(err.message));
    guestPage.on('console', (msg) => {
        if (msg.type() === 'error') {
            guestConsoleErrors.push(msg.text());
        }
    });

    // 1. Dono faz login e lê jogadores do elenco demo.
    await ownerPage.goto(`${base}/login`);
    await ownerPage.locator('#email').fill(demoEmail);
    await ownerPage.locator('#password').fill(demoPassword);
    await ownerPage.locator('[data-test="entrar"]').click();
    await ownerPage.waitForURL('**/jogadores');
    await ownerPage.locator('[data-player-id]').first().waitFor();
    assert.equal(
        await ownerPage.title(),
        'Jogadores e presença - Hockey Game',
        'Título da página autenticada deve manter sufixo único do app',
    );

    // Recarrega para garantir meta csrf-token atualizado para fetch JSON.
    await ownerPage.reload({ waitUntil: 'networkidle' });

    const rosterPlayers = await ownerPage
        .locator('[data-player-id]')
        .evaluateAll((cards) =>
            cards.slice(0, 3).map((card) => {
                const id = Number(card.getAttribute('data-player-id'));
                const name =
                    card.querySelector('h2')?.textContent?.trim() ?? '';
                const jerseyText =
                    card.querySelector('strong')?.textContent?.trim() ?? '#0';
                const jersey = Number(jerseyText.replace('#', ''));
                return { id, name, jersey_number: jersey, level: 4.0 };
            }),
        );
    assert.equal(rosterPlayers.length, 3, 'Seed demo deve fornecer 3+ jogadores');

    const [scorer, assistant, awayPlayer] = rosterPlayers;

    // 2. Dono cria uma partida via POST /partidas autenticado (seed demo não cria partidas).
    const now = new Date();
    const startedAt = new Date(now.getTime() - 25 * 60_000).toISOString();
    const finishedAt = now.toISOString();
    const goalAt1 = new Date(now.getTime() - 20 * 60_000).toISOString();
    const goalAt2 = new Date(now.getTime() - 10 * 60_000).toISOString();

    const createdMatch = await ownerPage.evaluate(
        async ({
            scorer,
            assistant,
            awayPlayer,
            startedAt,
            finishedAt,
            goalAt1,
            goalAt2,
        }) => {
            const csrf =
                document
                    .querySelector('meta[name="csrf-token"]')
                    ?.getAttribute('content') ?? '';
            const payload = {
                started_at: startedAt,
                finished_at: finishedAt,
                home_score: 2,
                away_score: 1,
                settings: {
                    minutes: 10,
                    periods: 2,
                    rest_seconds: 120,
                    countdown_seconds: 5,
                },
                roster: {
                    home: {
                        name: 'Verdes',
                        color: '#166534',
                        players: [scorer, assistant],
                    },
                    away: {
                        name: 'Azuis',
                        color: '#2563eb',
                        players: [awayPlayer],
                    },
                },
                timeline: [
                    {
                        at: startedAt,
                        type: 'start',
                        period: 1,
                        elapsed_seconds: 0,
                    },
                    {
                        at: finishedAt,
                        type: 'finish',
                        period: 2,
                        elapsed_seconds: 600,
                    },
                ],
                goals: [
                    {
                        id: 'e2e-gol-1',
                        team: 'home',
                        scorer_id: scorer.id,
                        scorer_name: scorer.name,
                        assist_id: assistant.id,
                        assist_name: assistant.name,
                        period: 1,
                        elapsed_seconds: 120,
                        remaining_seconds: 480,
                        recorded_at: goalAt1,
                    },
                    {
                        id: 'e2e-gol-2',
                        team: 'home',
                        scorer_id: scorer.id,
                        scorer_name: scorer.name,
                        assist_id: null,
                        assist_name: null,
                        period: 2,
                        elapsed_seconds: 300,
                        remaining_seconds: 300,
                        recorded_at: goalAt2,
                    },
                    {
                        id: 'e2e-gol-3',
                        team: 'away',
                        scorer_id: awayPlayer.id,
                        scorer_name: awayPlayer.name,
                        assist_id: null,
                        assist_name: null,
                        period: 2,
                        elapsed_seconds: 360,
                        remaining_seconds: 240,
                        recorded_at: goalAt2,
                    },
                ],
            };

            const res = await fetch('/partidas', {
                method: 'POST',
                credentials: 'same-origin',
                headers: {
                    Accept: 'application/json',
                    'Content-Type': 'application/json',
                    'X-Requested-With': 'XMLHttpRequest',
                    'X-CSRF-TOKEN': csrf,
                },
                body: JSON.stringify(payload),
            });
            return {
                status: res.status,
                body: await res.json(),
            };
        },
        {
            scorer,
            assistant,
            awayPlayer,
            startedAt,
            finishedAt,
            goalAt1,
            goalAt2,
        },
    );
    assert.equal(createdMatch.status, 201, 'POST /partidas deve retornar 201');
    const matchId = createdMatch.body.id;
    assert.ok(matchId > 0, 'ID da partida criada deve ser positivo');

    // 3. Dono ativa link público da partida na UI.
    await ownerPage.goto(`${base}/partidas/${matchId}`);
    const matchCard = ownerPage.locator('[data-test="card-link-publico"]');
    await matchCard.waitFor();
    await matchCard
        .getByRole('button', { name: 'Ativar link público' })
        .click();

    const matchUrlInput = matchCard.locator(
        'input[aria-label="URL do link público"]',
    );
    await matchUrlInput.waitFor();
    const matchPublicUrl = await matchUrlInput.inputValue();
    assert.ok(
        matchPublicUrl.startsWith(`${base}/p/partidas/`),
        'URL pública da partida deve apontar para /p/partidas/',
    );

    // 4. Contexto anônimo abre URL pública da partida (vê placar e gols, sem erros).
    const matchGuestRes = await guestPage.goto(matchPublicUrl);
    assert.equal(matchGuestRes?.status(), 200);
    await guestPage.getByText('Placar final').waitFor();
    assert.equal(
        await guestPage.title(),
        'Verdes × Azuis - Hockey Game',
        'Título da página pública da partida deve manter sufixo único do app',
    );
    await guestPage.getByRole('heading', { name: 'Verdes', level: 1 }).waitFor();
    await guestPage.getByRole('heading', { name: 'Azuis', level: 1 }).waitFor();
    await guestPage.getByText('2 × 1').waitFor();
    await guestPage
        .getByRole('heading', { name: 'Gols e assistências', exact: true })
        .waitFor();
    assert.ok(
        (await guestPage.getByText(scorer.name).count()) >= 1,
        'Página pública da partida deve exibir autor do gol',
    );
    assert.ok(
        (await guestPage.getByText(`Assistência: ${assistant.name}`).count()) >=
            1,
        'Página pública da partida deve exibir assistência',
    );
    assert.equal(
        await guestPage.locator('[data-test="card-link-publico"]').count(),
        0,
        'Visitante anônimo não pode ver controles de gestão',
    );
    assert.equal(guestPageErrors.length, 0, 'Zero pageerrors na partida pública');
    assert.equal(
        guestConsoleErrors.length,
        0,
        'Zero console errors na partida pública',
    );

    const matchOgImage = await guestPage
        .locator('meta[property="og:image"]')
        .getAttribute('content');
    const matchTwitterImage = await guestPage
        .locator('meta[name="twitter:image"]')
        .getAttribute('content');
    assert.equal(
        matchOgImage,
        `${matchPublicUrl}/imagem.png`,
        'og:image da partida deve apontar para /imagem.png',
    );
    assert.equal(
        matchTwitterImage,
        `${matchPublicUrl}/imagem.png`,
        'twitter:image da partida deve apontar para /imagem.png',
    );

    const matchImgRes = await guestContext.request.get(matchOgImage);
    assert.equal(matchImgRes.status(), 200);
    assert.equal(matchImgRes.headers()['content-type'], 'image/png');
    assert.ok(
        (matchImgRes.headers()['cache-control'] ?? '').includes('max-age=300'),
        'Cache-Control da imagem da partida deve incluir max-age=300',
    );
    assert.equal(
        matchImgRes.headers()['x-content-type-options'],
        'nosniff',
    );
    const matchImgBuf = await matchImgRes.body();
    assert.deepEqual(
        Array.from(matchImgBuf.subarray(0, 8)),
        [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a],
        'Resposta de imagem da partida deve ter assinatura PNG',
    );

    // 5. Dono ativa link público do jogador na UI.
    await ownerPage.goto(`${base}/estatisticas/jogadores/${scorer.id}`);
    await ownerPage.locator('[data-test="share-player-card-button"]').click();
    const playerLinkControls = ownerPage.locator(
        '[data-test="player-public-link-controls"]',
    );
    await playerLinkControls.waitFor();
    const playerPublicUrl = await playerLinkControls
        .locator('input[aria-label="URL pública do cartão do jogador"]')
        .inputValue();
    assert.ok(
        playerPublicUrl.startsWith(`${base}/p/jogadores/`),
        'URL pública do jogador deve apontar para /p/jogadores/',
    );

    // 6. Contexto anônimo abre URL pública do cartão do jogador (sem erros).
    const playerGuestRes = await guestPage.goto(playerPublicUrl);
    assert.equal(playerGuestRes?.status(), 200);
    await guestPage.locator('[data-test="player-trading-card"]').waitFor();
    assert.equal(
        await guestPage.title(),
        `${scorer.name} #${scorer.jersey_number} — Hockey Game`,
        'Título da página pública do jogador não deve duplicar sufixo Hockey Game',
    );
    assert.equal(
        (
            (await guestPage
                .locator('[data-test="player-card-name"]')
                .textContent()) ?? ''
        ).trim(),
        scorer.name,
    );
    assert.equal(
        (
            await guestPage
                .locator('[data-test="player-card-jersey"]')
                .innerText()
        ).trim(),
        `#${scorer.jersey_number}`,
    );
    assert.equal(
        (
            await guestPage
                .locator('[data-test="player-card-period-label"]')
                .innerText()
        ).trim(),
        'Tudo',
    );
    const cardAttrs = await guestPage
        .locator('[data-test="player-card-attributes"]')
        .innerText();
    assert.ok(cardAttrs.includes('JOG') && cardAttrs.includes('GOL'));
    assert.equal(
        await guestPage
            .locator('[data-test="player-public-link-controls"]')
            .count(),
        0,
        'Visitante anônimo não pode ver controles de gestão do cartão',
    );
    assert.equal(guestPageErrors.length, 0, 'Zero pageerrors no cartão público');
    assert.equal(
        guestConsoleErrors.length,
        0,
        'Zero console errors no cartão público',
    );

    const playerOgImage = await guestPage
        .locator('meta[property="og:image"]')
        .getAttribute('content');
    const playerTwitterImage = await guestPage
        .locator('meta[name="twitter:image"]')
        .getAttribute('content');
    assert.equal(
        playerOgImage,
        `${playerPublicUrl}/imagem.png`,
        'og:image do jogador deve apontar para /imagem.png',
    );
    assert.equal(
        playerTwitterImage,
        `${playerPublicUrl}/imagem.png`,
        'twitter:image do jogador deve apontar para /imagem.png',
    );

    const playerImgRes = await guestContext.request.get(playerOgImage);
    assert.equal(playerImgRes.status(), 200);
    assert.equal(playerImgRes.headers()['content-type'], 'image/png');
    assert.ok(
        (playerImgRes.headers()['cache-control'] ?? '').includes('max-age=300'),
        'Cache-Control da imagem do jogador deve incluir max-age=300',
    );
    assert.equal(
        playerImgRes.headers()['x-content-type-options'],
        'nosniff',
    );
    const playerImgBuf = await playerImgRes.body();
    assert.deepEqual(
        Array.from(playerImgBuf.subarray(0, 8)),
        [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a],
        'Resposta de imagem do jogador deve ter assinatura PNG',
    );

    // 7. Dono desativa ambos os links públicos na UI.
    await playerLinkControls
        .getByRole('button', { name: 'Desativar link' })
        .click();
    await ownerPage.locator('[data-test="confirm-accept"]').click();
    await playerLinkControls.waitFor({ state: 'hidden' });

    await ownerPage.goto(`${base}/partidas/${matchId}`);
    await matchCard.getByRole('button', { name: 'Desativar' }).click();
    await ownerPage.locator('[data-test="confirm-accept"]').click();
    await matchCard
        .getByRole('button', { name: 'Ativar link público' })
        .waitFor();

    // 8. Mesmas URLs no contexto anônimo agora exibem página 404.
    const consoleErrorsBefore404 = guestConsoleErrors.length;

    const disabledMatchRes = await guestPage.goto(matchPublicUrl);
    assert.equal(disabledMatchRes?.status(), 404);
    await guestPage.getByText('Erro 404').waitFor();
    await guestPage
        .getByRole('heading', { name: 'Página não encontrada' })
        .waitFor();

    const disabledPlayerRes = await guestPage.goto(playerPublicUrl);
    assert.equal(disabledPlayerRes?.status(), 404);
    await guestPage.getByText('Erro 404').waitFor();
    await guestPage
        .getByRole('heading', { name: 'Página não encontrada' })
        .waitFor();

    const disabledMatchImgRes = await guestContext.request.get(matchOgImage);
    assert.equal(disabledMatchImgRes.status(), 404);
    const disabledPlayerImgRes = await guestContext.request.get(playerOgImage);
    assert.equal(disabledPlayerImgRes.status(), 404);

    assert.equal(guestPageErrors.length, 0, 'Zero pageerrors nas páginas 404');
    const unexpectedGuestConsoleErrors = guestConsoleErrors
        .slice(consoleErrorsBefore404)
        .filter((text) => !text.includes('404'));
    assert.equal(
        unexpectedGuestConsoleErrors.length,
        0,
        `Erros inesperados de console no 404: ${unexpectedGuestConsoleErrors.join('; ')}`,
    );

    assert.equal(ownerPageErrors.length, 0, 'Zero pageerrors na sessão do dono');
    assert.equal(
        ownerConsoleErrors.length,
        0,
        'Zero console errors na sessão do dono',
    );

    console.log(
        'E2E público OK: criação da partida, ativação de links, visualização anônima e revogação 404.',
    );
} finally {
    await browser.close();
}
