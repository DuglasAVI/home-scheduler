import { useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Archive, ArchiveRestore, ArrowLeftRight, Check, Circle, House, Pencil, Plus, ShoppingBasket, Star, X } from 'lucide-react';
import { api, jsonOptions } from '../lib/api';
import './shopping.css';

type Props = { familyId: number; userId: number };
type Item = { id: number; title: string; author: string; planned: boolean; version: number };
type Home = { id: number; name: string; main: boolean; archived: boolean; items: Item[] };
type Change = { path: string; method: 'PUT' | 'POST' | 'DELETE'; data?: object };

function useHomes({ familyId, userId }: Props) {
  const client = useQueryClient();
  const queryKey = ['homes', userId, familyId];
  const base = '/api/families/' + familyId + '/homes';
  const query = useQuery({
    queryKey, queryFn: ({ signal }) => api<Home[]>(base, { signal }),
    refetchInterval: 10000, refetchOnMount: 'always',
  });
  const change = useMutation({
    mutationFn: ({ method, path, data }: Change) =>
      api(base + path, data ? jsonOptions(method, data) : { method }),
    onSettled: () => client.invalidateQueries({ queryKey }),
  });
  const feedback = <>
    {query.isLoading && <p role="status">Загружаем дома…</p>}
    {query.isError && <button className="text-button" onClick={() => query.refetch()}>Не удалось обновить список. Повторить</button>}
    {change.error && <p className="form-error" role="alert">{change.error.message}</p>}
  </>;
  return { homes: query.data ?? [], change, feedback };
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

export function Shopping(props: Props) {
  const { homes, change, feedback } = useHomes(props);
  const key = 'shopping:' + props.userId + ':' + props.familyId;
  const [selected, setSelected] = useState(() => localStorage.getItem(key) ?? '');
  const [planned, setPlanned] = useState(false);
  const [editing, setEditing] = useState<Item>();
  const field = useRef<HTMLInputElement>(null);
  const [title, setTitle] = useState('');
  const active = homes.filter(h => !h.archived);
  const all = selected === 'all' && active.length > 1;
  const current = active.find(h => String(h.id) === selected) ?? active.find(h => h.main);
  const groups = all ? active : current ? [current] : [];
  const count = (later: boolean) => groups.reduce((n, h) => n + h.items.filter(i => i.planned === later).length, 0);
  const reset = () => { setEditing(undefined); setTitle(''); };
  const submit = (home: Home) => {
    const path = '/' + home.id + '/items';
    if (!title.trim() || change.isPending) return;
    change.mutate(editing
      ? { method: 'PUT', path: path + '/' + editing.id, data: { title, planned, version: editing.version } }
      : { method: 'POST', path, data: { title, planned } }, { onSuccess: reset });
  };
  return <main className="shopping-board">
    {feedback}
    {current && <>
      <div className="shop-tools">
        <div className="shop-house"><House size={21}/>
          {active.length === 1 ? <strong>{current.name}</strong> :
            <select aria-label="Дом для покупок" disabled={change.isPending} value={all ? 'all' : String(current.id)}
              onChange={event => { setSelected(event.target.value); localStorage.setItem(key, event.target.value); reset(); }}>
              {active.map(h => <option key={h.id} value={h.id}>{h.name}{h.main ? ' · основной' : ''}</option>)}
              <option value="all">Все дома</option>
            </select>}
        </div>
        <div className="shop-tabs">
          {[false, true].map(later => <button key={String(later)} aria-pressed={planned === later} disabled={change.isPending}
            onClick={() => { setPlanned(later); reset(); }}>{later ? 'Запланированные' : 'Ближайшие'} <b>{count(later)}</b></button>)}
        </div>
      </div>
      {!all && <form className="shop-add" onSubmit={event => { event.preventDefault(); submit(current); }}>
        <input ref={field} aria-label="Название покупки" maxLength={160} required autoComplete="off" readOnly={change.isPending}
          placeholder={editing ? 'Изменить покупку' : planned ? 'Например, диван' : 'Что купить?'} value={title} onChange={event => setTitle(event.target.value)}/>
        <button className="primary-button" disabled={change.isPending || !title.trim()} aria-label={editing ? 'Сохранить покупку' : 'Добавить покупку'}>
          {editing ? <Check/> : <Plus/>}<span>{editing ? 'Сохранить' : 'Добавить'}</span>
        </button>
        {editing && <button type="button" className="icon-button" title="Отмена" onClick={reset}><X/></button>}
      </form>}
      {all && <p>Чтобы добавить покупку, выберите дом.</p>}
      {groups.map(home => {
        const items = home.items.filter(item => item.planned === planned);
        if (!items.length && all) return null;
        return <section key={home.id}>
          {all && <h2>{home.name}</h2>}
          {items.map(item => {
            const path = '/' + home.id + '/items/' + item.id;
            const move = planned ? 'В ближайшие' : 'В запланированные';
            return <div className="shop-row" key={item.id}>
              <button className="icon-button buy" disabled={change.isPending || !!editing} aria-label={'Куплено ' + item.title} title="Куплено · удалить"
                onClick={() => change.mutate({ method: 'DELETE', path: path + '/' + item.version })}><Circle size={23}/></button>
              <span>{item.title}<small>{item.author}</small></span>
              {!all && <button className="icon-button" title={'Изменить ' + item.title} disabled={change.isPending}
                onClick={() => { setEditing(item); setTitle(item.title); field.current?.focus(); }}><Pencil size={17}/></button>}
              <button className="icon-button" title={move + ' · ' + item.title} disabled={change.isPending || !!editing}
                onClick={() => change.mutate({ method: 'PUT', path, data: { title: item.title, planned: !planned, version: item.version } })}><ArrowLeftRight size={19}/></button>
            </div>;
          })}
        </section>;
      })}
      {!count(planned) ? <div className="shop-empty"><ShoppingBasket size={38}/><strong>{planned ? 'Пока ничего не запланировано' : 'Список пока пуст'}</strong></div>
        : <small>Купили товар? Нажмите на кружок, чтобы сразу удалить его. Стрелки переносят товар в другой список.</small>}
    </>}
  </main>;
}
