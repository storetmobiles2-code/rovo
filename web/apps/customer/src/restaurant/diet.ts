import type { VegType } from '@rovo/api-client';
import type { FoodType } from '@rovo/ui';

export const vegToFood = (v: VegType): FoodType =>
  v === 'VEG' ? 'veg' : v === 'EGG' ? 'egg' : 'nonveg';
