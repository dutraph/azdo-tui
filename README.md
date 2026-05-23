# azdo — uma TUI estilosa para o Azure DevOps

Inspirada em [k9s](https://k9scli.io/) e [argonaut](https://github.com/argoproj-labs/argocd-tui), construída em Go com **Bubble Tea + Lipgloss**. Cobre Pipelines, Repos, Pull Requests e Approvals.

## Instalação

### Opção A — `go install` (mais rápido)

```bash
go install github.com/dutraph/azdo-tui/cmd/azdo@latest
```

Garanta que `$(go env GOBIN)` (ou `$(go env GOPATH)/bin`) está no `PATH`. O nome do binário fica `azdo`.

### Opção B — script de instalação

```bash
curl -fsSL https://raw.githubusercontent.com/dutraph/azdo-tui/main/install.sh | bash
# ou com prefix custom:
PREFIX="$HOME/.local" curl -fsSL https://raw.githubusercontent.com/dutraph/azdo-tui/main/install.sh | bash
# ou uma tag específica:
REF=v1.0.0 curl -fsSL https://raw.githubusercontent.com/dutraph/azdo-tui/main/install.sh | bash
```

### Opção C — release binário

Baixe o binário pré-compilado da [página de releases](https://github.com/dutraph/azdo-tui/releases) (darwin / linux × amd64 / arm64), confira o SHA256 em `SHA256SUMS`, e copie pra um diretório do PATH.

### Opção D — build local

```bash
git clone https://github.com/dutraph/azdo-tui.git
cd azdo-tui

# build local (gera ./azdo no diretório do projeto)
make                      # ou: go build -o azdo ./cmd/azdo

# instalar a nivel de SO (default: /usr/local/bin)
make install              # bump patch automático: 1.0.0 → 1.0.1 → 1.0.2 …
make install VERSION=1.1.0
                          # define a versão exata (qualquer x.y.z)
make install PREFIX=$HOME/.local
                          # instala em outro lugar
make version              # mostra a versão atual (lê o arquivo VERSION)
make uninstall            # remove
```

A versão é gerenciada pelo arquivo `VERSION` na raiz do repo. Cada `make install` reescreve esse arquivo com a versão nova e a estampa no binário via `-ldflags "-X github.com/dutraph/azdo-tui/internal/version.Version=<x.y.z>"`, então `azdo version` sempre bate com o que o `VERSION` mostra. Sem `VERSION=…` o Makefile só incrementa o patch; passando `VERSION=…` você define exatamente o valor. Lembrar de commitar o `VERSION` (e taggar `vX.Y.Z` se quiser que o GitHub Actions publique uma release).

`make help` lista todos os targets.

## Pré-requisitos

- Go 1.22+ (para build a partir do source)
- `git` (para `azdo` clonar repos e para o `install.sh`)
- `vim`/`nvim` ou outro `$EDITOR` (para editar arquivos e YAMLs de pipeline)
- `less` ou outro `$PAGER` (logs concluídos + diffs)

## Setup inicial

```bash
azdo login           # adiciona uma nova org (ou atualiza uma existente)
                     # e oferece deixá-la ativa
azdo orgs            # lista todas as orgs configuradas (★ = ativa)
azdo switch <org>    # troca a org ativa pelo shell
azdo pat             # rotaciona o PAT só da org ativa (terminal-only)
```

Dentro da TUI o comando `:org` (ou `:orgs` / `:ctx`, no estilo k9s) abre um picker das orgs configuradas — `⏎` troca em tempo real (rebuilda o api client, reseta pra tela de projetos da nova org, mostra toast). `azdo login` repetido pra mesma org NÃO apaga o PAT existente — só atualiza os campos que você preencher.

O arquivo de config agora suporta múltiplas orgs:

```yaml
orgs:
  - name: Contoso
    pat: <token>
    project: Web
    clone_protocol: https
  - name: ContosoDev
    pat: <token>
    project: Mobile
active: Contoso
```

Configs antigas (single-org, só com `organization:` + `pat:` no topo) são migradas automaticamente no primeiro Load — não tem nada que fazer manualmente.

Dentro da TUI o comando `:pat` abre o **gerenciador de PATs** com duas modalidades:

**Modo "create" (default)** — a TUI cria o PAT direto via API:
- Nome (default: `azdo-tui-AAAA-MM-DD`)
- Validade em dias (default `60`)
- Toggle "all orgs" (default: só sua organização)
- Checklist de escopos com descrição (Build, Code, Approvals, Project, Tokens, etc.) — os recomendados já vêm marcados
- `ctrl+s` cria o PAT, salva no `config.yaml` (chmod 0600) e atualiza o header de auth do client na hora — nenhuma chamada subsequente precisa do PAT antigo

Pra isso funcionar o PAT atual precisa carregar a permissão **Tokens (read & manage)** (`vso.tokens`). Se ele não tiver, o azdo te avisa com um erro claro e oferece o modo paste.

**Modo "paste"** (`ctrl+p` dentro do view) — cole um PAT que você criou pelo browser. Mesma página manual de antes:

```
https://dev.azure.com/<org>/_usersSettings/tokens
```

A URL é só impressa na tela, **não abre navegador automaticamente** — fluxo é 100% terminal. Em ambos os modos o input do token é mascarado.

Escopos mínimos recomendados (escolhidos por padrão no formulário):

| Recurso | Escopo |
| --- | --- |
| Pipelines (read + execute + manage) | `vso.build_execute` |
| Build (cancel/retry) | `vso.build_execute` |
| Approvals | `vso.release_execute` |
| Code (repos, PRs, files, commits) | `vso.code_write` + `vso.code_status` |
| Project & team metadata | `vso.project` |
| Criar PATs pelo azdo | `vso.tokens` (opcional · marque pra poder usar create-mode depois) |

A config fica em `$XDG_CONFIG_HOME/azdo/config.yaml` com permissão `0600`. O Azure DevOps mostra o valor do token uma única vez — se você perder, é só rodar `:pat` ou `azdo pat` de novo.

## Fluxo de navegação

```
azdo  →  Projects (escolhe um)
              │
              ▼
         Project menu  ─── p ─▶ Pipelines  ─── ⏎ ─▶ Runs  ─── ⏎ ─▶ Logs (live)
              │
              ├──── r ─────▶ Repos       ─── ⏎ ─▶ Branches ─── ⏎ ─▶ Files / Commits
              │                          ─── p ─▶ Pull Requests (do repo)
              │
              ├──── w ─────▶ Pull Requests (todos os repos do projeto)
              │
              └──── a ─────▶ Approvals pendentes
```

A TUI sempre abre na **lista de projetos** da sua organização (o "default project" da config aparece marcado com ★). Esc volta uma camada; `0` te leva de volta pra lista de projetos a qualquer momento (útil pra trocar de projeto).

## Atalhos globais

| Tecla | Ação |
| --- | --- |
| `0` | Voltar à lista de projetos |
| `1` | Pipelines (precisa de projeto selecionado) |
| `2` | Repos |
| `3` | Pull Requests (todos os repos) |
| `4` | Approvals pendentes |
| `:` | Command bar com autocomplete (ghost text · → ou Tab aceita). Comandos: `projects`, `menu`, `pipelines`, `repos`, `prs`, `approvals`, `pat`, `org` / `orgs` / `ctx`, `back`, `help`, `quit` |
| `/` | Filtro local com autocomplete dos nomes da lista atual (→ ou Tab aceita a sugestão) |
| `?` | Overlay de ajuda |
| `r` | Recarregar a view atual |
| `Esc` / `Backspace` | Voltar uma view |
| `q` / `Ctrl+C` | Sair |
| `g` / `G` | Topo / fim |
| `j` / `k` / `↑` / `↓` | Navegação |
| `J` / `K` / `⇧↑` / `⇧↓` | Salto rápido de 5 linhas |
| `Ctrl+D` / `Ctrl+U` | Meia página (default do bubbles/table) |

No menu do projeto: `p` Pipelines · `r` Repos · `w` Pull Requests · `a` Approvals.

## Pipelines

```
1 → Pipelines
  ⏎  abre runs
  e  edita o YAML do pipeline no $EDITOR (default vim, com :set nu
     já ligado). Resolve sozinho repositório + branch + caminho via
     /pipelines/{id}, baixa o arquivo, suspende a TUI, abre o editor.
     No :wq, se mudou algo, abre prompt de commit (mesmo input do
     files view — começa vazio, placeholder "update pipeline <nome>",
     ⏎ commita, esc descarta).
  n  novo run (form de parâmetros + stages)
     - Branch override (placeholder = default do pipeline)
     - Lista cada parameter declarado no YAML do pipeline. Para
       choice (`values: […]`), ␣ cicla as opções; pra string/number
       você só digita. Empty = usa o default do YAML.
     - Lista cada stage; ␣ desmarca pra fazer skip daquele stage
       (manda stagesToSkip pra API).
     - ctrl+s enfileira o run · esc cancela
2 → Runs
  ⏎  abre logs em tempo real (auto-follow se in-progress)
  n  novo run · c cancelar · R retry
3 → Run (estilo k9s — lista, depois detalhe)
  Tela 1: Árvore Stages → Jobs → Steps (tela cheia)
    ↑/↓ ou k/j   navega
    →/l          expande · ←/h colapsa (ou pula pro pai)
    ␣           toggle expand
    E / W        expand all / collapse all
    ⏎           abre o log do step:
                  · step `inProgress` → live stream view (poll a cada
                    1.5s, segue como `tail -f`, `f` toggle follow,
                    `r` poll manual, `q`/esc fecha)
                  · step concluído → abre no $PAGER (less -R) com
                    todas as cores e atalhos vim
    r            refresh · X cancela o run
  Ao apertar ⏎ num step CONCLUÍDO:
    azdo baixa o log, escreve em um tempfile, e abre no seu
    $PAGER (default: `less -R`, que preserva as cores ANSI).
    Daí você tem todos os atalhos do less:
      /           busca · n/N próximo/anterior match
      g / G       topo / fim
      PgUp/PgDn   paginação · espaço
      h           help do less
      q           sai do less e volta pra árvore
    O tempfile é apagado quando você sai do pager.
4 → Approvals (gates que estão te esperando)
  Cada linha: pipeline · aprovadores (com status: ⏳ ✓ ✗) · instruções · há quanto tempo
  ⏎    abre painel de detalhes com instruções completas e status individual
       de cada aprovador (incluindo comentários que outros já deixaram)
  a    aprovar — abre prompt de comentário opcional (⏎ confirma · esc cancela)
  x    rejeitar — mesma coisa, com comentário opcional
  r    refresh
```

## Repos

```
2 → Repos
  ⏎  branches do repo
  N  novo repo (abre overlay com input pro nome, ⏎ cria via API e
     já inicializa com README.md na branch `main` — a TUI faz
     CreateRepository + push do initial commit pra você poder usar
     o repo imediatamente)
  p  pull requests do repo
  c  git clone — wizard de 2 passos:
       passo 1: protocolo
         [s] ssh   (default · ⏎)
         [h] https
       passo 2: destino
         path: ./<repo-name>   (editável; ~/ expande pro home)
         ⏎ clona · esc cancela
     em seguida suspende a TUI e roda `git clone <url> <path>`
     mostrando o progresso. Quando termina, volta pra TUI com
     toast "Cloned <repo> → <path>".
3 → Branches
  ⏎  browse de arquivos no branch
  N  novo branch — overlay com input pro nome; base = branch selecionado.
     Cria via API (POST /refs) — não precisa clonar.
  l  commits recentes
4 → Files (single-pane, mesmo estilo das outras listas)
  ⏎  abre o arquivo no $PAGER (less -R) ou entra na pasta
  e  edita o arquivo selecionado no $EDITOR (default: vim, com :set nu
     ligado por padrão pra vim/nvim/view/gvim/mvim)
     1. baixa o arquivo, escreve em tempfile
     2. suspende a TUI, abre o vim
     3. quando vc :wq do vim, se mudou algo, abre prompt de commit
        (input começa vazio · placeholder "update <path>" mostra a sugestão
         de default · ⏎ confirma · esc descarta as mudanças)
     4. commit é pushado via API pra branch atual
  L  histórico de commits do branch atual (Enter num commit
     abre o diff completo no $PAGER com cores ANSI tipo git log -p:
       · vermelho-bold pra deleções (-)
       · verde-bold pra adições (+)
       · amarelo-bold pra marcadores de conflito (<<<<<<<, =======, >>>>>>>)
       · magenta pros @@ hunks
       · ciano-bold pros file headers)
  u  pasta pai
5 → PRs
  Tabs no topo: ACTIVE · COMPLETED · ABANDONED · ALL
    ⇥ / ⇧⇥   troca de tab (cycle / reverse)
  ⏎          detalhes (threads, votos, autor)
  a/w/x      approve / wait for author / reject
  /          filtro de texto com autocomplete · r refresh
6 → PR detail
  a/w/x      vota (approve / wait for author / reject)
  f          abre a lista de arquivos afetados pelo PR
7 → PR files (do PR detail · tecla f)
  ⏎          gera o diff (source vs merge base) e abre no $PAGER
             com as mesmas cores do diff de commit:
               · verde-bold (+) · vermelho-bold (-)
               · amarelo-bold pros marcadores de conflito
               · ciano-bold pros file headers · magenta pros @@ hunks
  r          refresh
```

Sobre PR status: o Azure DevOps tem só 4 estados — `active`, `completed`, `abandoned` e `all`. Não existe um estado "rejected" pra PR; "rejeição" é só um voto em um PR que continua `active`.

## Arquitetura

```
cmd/azdo/main.go        entry point + comando `login`
internal/config         leitura/gravação do PAT
internal/api            cliente REST hand-rolled (sem o SDK pesado)
  client.go             core (basic auth com PAT)
  pipelines.go          pipelines, runs, builds, approvals
  repos.go              repos, branches, items, commits
  pullrequests.go       PRs, threads, voto
  types.go              types compartilhados
internal/theme          paleta + estilos lipgloss (status icons, badges)
internal/ui             Bubble Tea
  app.go                root model + header/footer/help
  *_view.go             cada tela
```

## Próximos passos sugeridos

- Cache local entre sessões (last project, last filter)
- View de Artifacts (downloads)
- Diff de PR (file tree + inline diff)
- Aprovação inline na timeline do run
- Boards/Work items
- Notifications/Service hooks
- Suporte a múltiplas orgs no command bar (`:ctx <org>`)
