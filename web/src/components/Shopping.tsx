import { useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Archive, ArchiveRestore, ArrowLeftRight, Check, Circle, House, Pencil, Plus, Star, X } from 'lucide-react';
import { api, jsonOptions } from '../lib/api';
import { useSession } from './Session';
import { snapshot } from '../lib/snapshots';
import { commit, localHomes, type Home, type Item } from '../lib/outbox';
import { Dialog } from './Dialog';
import './shopping.css';

type Props = { familyId: number; userId: number };
type Category = { id: number; name: string };
type Change = { path: string; method: 'PUT' | 'POST'; data?: object }
  | { home: number; item?: Item; input?: Pick<Item, 'title' | 'categoryId' | 'planned'> };

export function homesQuery(user: number, family?: number) {
  return snapshot<{ homes: Home[]; categories: Category[] }>(['homes', user, family],
    '/api/families/' + family + '/homes?categories=1');
}

function useHomes({ familyId, userId }: Props) {
  const client = useQueryClient();
  const { user, changes, offline } = useSession();
  const base = '/api/families/' + familyId + '/homes';
  const query = useQuery({
    ...homesQuery(userId, familyId),
    refetchInterval: 10000, refetchOnMount: 'always',
  });
  const change = useMutation({
    networkMode: 'always',
    mutationFn: async (action: Change) => {
      if ('home' in action) {
        const { item, home, input } = action;
        return commit(client, userId, {
          kind: 'homes', family: familyId, id: item?.id ?? 0, version: item?.version ?? 1,
          title: input?.title ?? item!.title, home, input,
        }, offline);
      }
      const { method, path, data } = action;
      await api(base + path, data ? jsonOptions(method, data) : { method });
      await client.invalidateQueries({ queryKey: ['homes', userId, familyId] });
    },
  });
  const feedback = <>
    {query.isLoading && <p role="status">Загружаем дома…</p>}
    {offline && !query.data && <p>Покупки ещё не загружены на это устройство.</p>}
    {!offline && query.isError && <button className="text-button" onClick={() => query.refetch()}>Не удалось обновить список. Повторить</button>}
    {change.error && <p className="form-error" role="alert">{change.error.message}</p>}
  </>;
  return { homes: localHomes(query.data?.homes ?? [], changes, familyId, user), categories: query.data?.categories ?? [], change, feedback };
}

export function HomeSettings(props: Props) {
  const { homes, change, feedback } = useHomes(props);
  const [editing, setEditing] = useState<number>();
  const [name, setName] = useState('');
  const edit = (home?: Home) => {
    setEditing(home?.id);
    setName(home?.name ?? '');
    change.reset();
  };
  return <section className="house-settings">
    <h3>Дома семьи</h3>
    <p>Покупки из Telegram без указания дома попадут в основной дом. Например, «Надо купить молоко».</p>
    {homes.map(home => <div key={home.id} className="house-row">
      <span>{home.name}<small>{home.main ? 'Основной' : home.archived ? 'В архиве' : ''}</small></span>
      <button className="icon-button" disabled={change.isPending} title={'Переименовать ' + home.name} onClick={() => edit(home)}><Pencil size={18}/></button>
      {!home.main && !home.archived && <button className="icon-button" disabled={change.isPending}
        title={'Сделать основным ' + home.name} onClick={() => change.mutate({ method: 'PUT', path: '/' + home.id + '/main' })}><Star size={19}/></button>}
      {!home.main && <button className="icon-button" disabled={change.isPending}
        title={(home.archived ? 'Вернуть из архива ' : 'В архив ') + home.name}
        onClick={() => change.mutate({ method: 'PUT', path: '/' + home.id, data: { name: home.name, archived: !home.archived } }, { onSuccess: () => edit() })}>
        {home.archived ? <ArchiveRestore size={18}/> : <Archive size={18}/>}</button>}
    </div>)}
    {homes.length > 1 && <small>Звезда выбирает основной дом для всей семьи. Архив скрывает дом вместе с его списками.</small>}
    <form className="house-form" onSubmit={event => {
      event.preventDefault();
      if (!name.trim() || change.isPending) return;
      change.mutate({ method: editing ? 'PUT' : 'POST', path: editing ? '/' + editing : '',
        data: { name, archived: homes.find(h => h.id === editing)?.archived ?? false } }, { onSuccess: () => edit() });
    }}>
      <input aria-label="Название дома" placeholder="Название дома" maxLength={60} required disabled={change.isPending}
        value={name} onChange={event => setName(event.target.value)} />
      <button className="secondary-button" disabled={!name.trim() || change.isPending}>{editing ? 'Сохранить дом' : 'Добавить дом'}</button>
      {editing && <button type="button" className="icon-button" onClick={() => edit()} title="Отмена"><X/></button>}
    </form>
    {feedback}
  </section>;
}

// Built-in lists have no category ID in storage.
const immediate = 0;
const later = -1;
const builtIn = [{ id: immediate, name: 'Ближайшие' }, { id: later, name: 'Запланированные' }];
const listOf = (item: Item) => item.planned ? later : item.categoryId;
const destination = (id: number) => ({ planned: id === later, categoryId: Math.max(0, id) });

export function Shopping(props: Props) {
  const { offline } = useSession();
  const { homes, categories, change, feedback } = useHomes(props);
  const client = useQueryClient();
  const [selected, setSelected] = useState(immediate);
  const [editor, setEditor] = useState<Category>();
  const lists = [...builtIn, ...categories];
  const current = lists.find(c => c.id === selected) ?? builtIn[0];
  const active = homes.filter(home => !home.archived);
  const count = (id: number) => active.reduce((n, h) => n + h.items.filter(i => listOf(i) === id).length, 0);
  const save = useMutation({
    mutationFn: ({ id, name, remove }: Category & { remove?: boolean }) => {
      const url = '/api/families/' + props.familyId + '/shopping-categories' + (id ? '/' + id : '');
      return api<Category>(url, remove ? { method: 'DELETE' } : jsonOptions(id ? 'PUT' : 'POST', { name }));
    },
    onSuccess: async (result, input) => {
      await client.invalidateQueries({ queryKey: ['homes', props.userId, props.familyId] });
      setSelected(input.remove ? immediate : result.id);
      setEditor(undefined);
    },
  });
  const open = (category: Category) => { save.reset(); setEditor(category); };
  return <main className="shopping-board">
    {feedback}
    <div className="shop-tabs">
      {lists.map(list => <button key={list.id} aria-pressed={current.id === list.id} disabled={change.isPending}
        onClick={() => setSelected(list.id)}>{list.name} <b>{count(list.id)}</b></button>)}
    </div>
    {!offline && <div className="category-tools">
      <button className="text-button" disabled={change.isPending} onClick={() => open({ id: 0, name: '' })}><Plus size={17}/>Категория</button>
      {current.id > 0 && <button className="text-button" disabled={change.isPending} onClick={() => open(current)}><Pencil size={15}/>Изменить категорию</button>}
    </div>}
    {editor && <Dialog title={editor.id ? 'Изменить категорию' : 'Новая категория'} onClose={() => !save.isPending && setEditor(undefined)}>
      <form className="entry-form" onSubmit={event => {
        event.preventDefault();
        if (editor.name.trim() && !save.isPending) save.mutate(editor);
      }}>
        <label>Название категории<input autoFocus maxLength={48} required placeholder="Например, Новый год"
          value={editor.name} onChange={event => setEditor({ ...editor, name: event.target.value })}/></label>
        <small>Категория будет доступна всей семье во всех домах.</small>
        {save.error && <p className="form-error" role="alert">{save.error.message}</p>}
        <button className="primary-button" disabled={save.isPending || !editor.name.trim()}>{editor.id ? 'Сохранить категорию' : 'Создать категорию'}</button>
        {editor.id > 0 && <button className="danger-button" type="button" disabled={save.isPending}
          onClick={() => { if (window.confirm('Удалить пустую категорию во всех домах?')) save.mutate({ ...editor, remove: true }); }}>Удалить категорию</button>}
      </form>
    </Dialog>}
    {active.map(home => <HomeList key={home.id + ':' + current.id} home={home} selected={current.id} lists={lists} change={change} />)}
    {count(current.id) > 0 && <small>Купили товар? Нажмите на кружок, чтобы сразу удалить его. Стрелки переносят товар в другой список.</small>}
  </main>;
}

function HomeList({ home, selected, lists, change }: {
  home: Home;
  selected: number;
  lists: Category[];
  change: ReturnType<typeof useHomes>['change'];
}) {
  const planned = selected === later;
  const items = home.items.filter(item => listOf(item) === selected);
  const [moving, setMoving] = useState<Item>();
  const transfer = (item: Item, id: number) => change.mutate({
    home: home.id, item, input: { title: item.title, ...destination(id) },
  }, { onSuccess: () => setMoving(undefined) });
  const [editing, setEditing] = useState<Item>();
  const field = useRef<HTMLInputElement>(null);
  const [title, setTitle] = useState('');
  const reset = () => { setEditing(undefined); setTitle(''); };
  const submit = () => {
    if (!title.trim() || change.isPending) return;
    change.mutate({ home: home.id, item: editing, input: { title, ...destination(selected) } }, { onSuccess: reset });
  };
  return <section className="home-list" aria-label={home.name}>
    <h2 className="shop-house"><House size={21}/>{home.name}{home.main && <small>Основной</small>}</h2>
    <form className="shop-add" onSubmit={event => { event.preventDefault(); submit(); }}>
      <input ref={field} aria-label="Название покупки" maxLength={160} required autoComplete="off" readOnly={change.isPending}
        placeholder={editing ? 'Изменить покупку' : planned ? 'Например, диван' : 'Что купить?'} value={title} onChange={event => setTitle(event.target.value)}/>
      <button className="primary-button" disabled={change.isPending || !title.trim()} aria-label={editing ? 'Сохранить покупку' : 'Добавить покупку'}>
        {editing ? <Check/> : <Plus/>}<span>{editing ? 'Сохранить' : 'Добавить'}</span>
      </button>
      {editing && <button type="button" className="icon-button" title="Отмена" onClick={reset}><X/></button>}
    </form>
    {items.map(item => {
      const move = lists.length > 2 ? 'Перенести' : planned ? 'В ближайшие' : 'В запланированные';
      return <div className="shop-row" key={item.id}>
        <button className="icon-button buy" disabled={change.isPending || !!editing} aria-label={'Куплено ' + item.title} title="Куплено · удалить"
          onClick={() => change.mutate({ home: home.id, item })}><Circle size={23}/></button>
        <span>{item.title}<small>{item.author}</small></span>
        <button className="icon-button" title={'Изменить ' + item.title} disabled={change.isPending}
          onClick={() => { setEditing(item); setTitle(item.title); field.current?.focus(); }}><Pencil size={17}/></button>
        <button className="icon-button" title={move + ' · ' + item.title} disabled={change.isPending || !!editing}
          onClick={() => { if (lists.length > 2) { change.reset(); setMoving(item); } else transfer(item, planned ? immediate : later); }}><ArrowLeftRight size={19}/></button>
      </div>;
    })}
    {moving && <Dialog title="Перенести покупку" onClose={() => setMoving(undefined)}>
      <div className="entry-form">
        <strong>{moving.title} · {home.name}</strong>
        {lists.filter(c => c.id !== selected).map(c => <button key={c.id} className="secondary-button" disabled={change.isPending}
          onClick={() => transfer(moving, c.id)}>{c.name}</button>)}
        {change.error && <p className="form-error" role="alert">{change.error.message}</p>}
      </div>
    </Dialog>}
    {!items.length && <small className="shop-empty">{planned ? 'Пока ничего не запланировано' : 'Список пока пуст'}</small>}
  </section>;
}
