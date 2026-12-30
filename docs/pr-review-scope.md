# Escopo da revisão e leitura de contexto

O alvo de `review --pr` são as mudanças do pull request. Isso não restringe
as leituras aos arquivos alterados: para entender o impacto, o Aurum também
resolve referências, importadores e dependentes fora do diff. O pacote de
contexto traz símbolos, referências, dependentes e trechos de uso; não envia
automaticamente o conteúdo de todo o repositório ao modelo.

## Contratos existentes

- A [arquitetura do prompt](architecture.md#prompt-de-revisao) prevê diff,
  contexto de codebase, regras, skills e evidências. Limites explícitos e a
  janela do modelo governam o orçamento; [PRs grandes](configuration.md#pr-grande-diff-local-e-revisao-em-lotes)
  usam lotes e declaram qualquer cobertura parcial.
- O [contexto e a continuidade](review-quality.md#contexto-e-continuidade)
  distinguem as informações já fornecidas das consultas adicionais.
  `read_file`, `search_text` e `find_symbol` dependem de deliberação habilitada
  e de um provedor que chama ferramentas. Essas consultas não estão
  disponíveis em toda execução.
- `internal/context/resolver.go` usa limites zero por padrão: procura
  referências nos arquivos elegíveis sem um teto próprio de arquivos,
  bytes ou dependentes. O checkout confiável, os caminhos ignorados e as
  exclusões de segredos continuam delimitando o que pode ser lido.
- O diff local de `review --base` conserva o contexto integral dos arquivos
  alterados, como define `BuildDiffFile`. O diff de PR fornecido pelo GitHub
  conserva suas janelas de contexto. `review --completo` muda o alvo para a
  árvore inteira; não é o único modo que pode ler arquivos fora da mudança.

## Otimização de metadados

A enumeração de uma árvore com Git disponível usa `git ls-tree -r -z`.
Antes de listar uma árvore pelo seu identificador, a leitura do diff confirma o tipo do objeto com `git cat-file -t`. A listagem devolve os mesmos caminhos, modos e identificadores dos blobs que
antes eram obtidos por chamadas de `cat-file` para cada diretório. Nomes com
tab, newline e Unicode são preservados; gitlinks continuam fora do mapa de
blobs. Sem Git, permanece o leitor de objetos soltos.

Essa otimização não altera a construção dos hunks, o contexto integral do
modo local, o resolvedor de dependências, os limites do modelo ou os critérios
de cobertura e de veredito. A prova de compatibilidade compara os resultados dos dois backends
e verifica a presença de contexto longe da alteração.

A verificação de integridade do checkout continua comparando arquivos em
disco com o commit revisado. Ler esses arquivos para verificar integridade
ou dependências não equivale a tratar todos como alterações do PR.

## Prazo do modelo

`AURUMCODE_LLM_TIMEOUT_SECONDS` configura o prazo de cada chamada do modelo
no CLI. O workflow reutilizável ainda não o expõe como input. Esse prazo é
independente da coleta de metadados, e não foi alterado nesta otimização.
Uma execução que falha ou não consegue obter a decisão do modelo continua
sujeita à política de revisão inconclusiva.

## Validação de desenvolvimento

```bash
.board/bin/go-shared exec -w "$PWD" go test ./internal/analyzer -run '^Test(Native|Diff|RangeDiff|PathDiffs|OpenRepo|ResolveRef)' -count=1
.board/bin/go-shared exec -w "$PWD" go test ./internal/analyzer -run '^$' -bench BenchmarkTreeMetadataListing -benchtime=1x -benchmem
```

O benchmark compara apenas a enumeração da mesma árvore, verificando a
igualdade dos mapas antes de medir. Não mede acurácia nem o tempo total de
uma revisão com modelo.
