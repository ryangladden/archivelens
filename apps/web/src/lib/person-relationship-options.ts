export const relationshipOptions = [
  ['Partners', [['husband','Husband'],['wife','Wife'],['spouse','Spouse'],['partner','Partner'],['fiance','Fiancé'],['fiancee','Fiancée'],['boyfriend','Boyfriend'],['girlfriend','Girlfriend'],['ex_husband','Ex-husband'],['ex_wife','Ex-wife'],['former_spouse','Former spouse'],['ex_partner','Ex-partner']]],
  ['Immediate family', [['mother','Mother'],['father','Father'],['parent','Parent'],['son','Son'],['daughter','Daughter'],['child','Child'],['brother','Brother'],['sister','Sister'],['sibling','Sibling'],['stepmother','Stepmother'],['stepfather','Stepfather'],['stepparent','Stepparent'],['stepson','Stepson'],['stepdaughter','Stepdaughter'],['stepchild','Stepchild'],['stepbrother','Stepbrother'],['stepsister','Stepsister'],['stepsibling','Stepsibling'],['half_brother','Half-brother'],['half_sister','Half-sister'],['half_sibling','Half-sibling'],['foster_mother','Foster mother'],['foster_father','Foster father'],['foster_parent','Foster parent'],['foster_son','Foster son'],['foster_daughter','Foster daughter'],['foster_child','Foster child'],['foster_brother','Foster brother'],['foster_sister','Foster sister'],['foster_sibling','Foster sibling'],['adoptive_mother','Adoptive mother'],['adoptive_father','Adoptive father'],['adoptive_parent','Adoptive parent'],['adopted_son','Adopted son'],['adopted_daughter','Adopted daughter'],['adopted_child','Adopted child']]],
  ['Extended family', [['grandmother','Grandmother'],['grandfather','Grandfather'],['grandparent','Grandparent'],['grandson','Grandson'],['granddaughter','Granddaughter'],['grandchild','Grandchild'],['great_grandmother','Great-grandmother'],['great_grandfather','Great-grandfather'],['great_grandparent','Great-grandparent'],['great_grandson','Great-grandson'],['great_granddaughter','Great-granddaughter'],['great_grandchild','Great-grandchild'],['aunt','Aunt'],['uncle','Uncle'],['aunt_or_uncle','Aunt or uncle'],['niece','Niece'],['nephew','Nephew'],['niece_or_nephew','Niece or nephew'],['great_aunt','Great-aunt'],['great_uncle','Great-uncle'],['great_aunt_or_uncle','Great-aunt or uncle'],['great_niece','Great-niece'],['great_nephew','Great-nephew'],['great_niece_or_nephew','Great-niece or nephew'],['cousin','Cousin'],['guardian','Guardian'],['ward','Ward'],['mother_in_law','Mother-in-law'],['father_in_law','Father-in-law'],['parent_in_law','Parent-in-law'],['son_in_law','Son-in-law'],['daughter_in_law','Daughter-in-law'],['child_in_law','Child-in-law'],['brother_in_law','Brother-in-law'],['sister_in_law','Sister-in-law'],['sibling_in_law','Sibling-in-law']]],
  ['Community', [['friend','Friend'],['best_friend','Best friend'],['family_friend','Family friend'],['childhood_friend','Childhood friend'],['acquaintance','Acquaintance'],['roommate','Roommate'],['neighbor','Neighbor'],['coworker','Coworker'],['boss','Boss'],['employee','Employee'],['business_partner','Business partner'],['client','Client'],['service_provider','Service provider'],['teacher','Teacher'],['professor','Professor'],['student','Student'],['classmate','Classmate'],['mentor','Mentor'],['mentee','Mentee'],['coach','Coach'],['athlete','Athlete'],['teammate','Teammate'],['caregiver','Caregiver'],['care_recipient','Care recipient'],['religious_leader','Religious leader'],['congregant','Congregant'],['landlord','Landlord'],['tenant','Tenant']]]
] as const;

const maleTerms = new Set([
  'husband', 'fiance', 'boyfriend', 'ex_husband', 'father', 'stepfather', 'foster_father', 'adoptive_father',
  'son', 'stepson', 'foster_son', 'adopted_son', 'brother', 'stepbrother', 'half_brother', 'foster_brother',
  'grandfather', 'grandson', 'great_grandfather', 'great_grandson', 'uncle', 'nephew', 'great_uncle', 'great_nephew',
  'father_in_law', 'son_in_law', 'brother_in_law'
]);
const femaleTerms = new Set([
  'wife', 'fiancee', 'girlfriend', 'ex_wife', 'mother', 'stepmother', 'foster_mother', 'adoptive_mother',
  'daughter', 'stepdaughter', 'foster_daughter', 'adopted_daughter', 'sister', 'stepsister', 'half_sister', 'foster_sister',
  'grandmother', 'granddaughter', 'great_grandmother', 'great_granddaughter', 'aunt', 'niece', 'great_aunt', 'great_niece',
  'mother_in_law', 'daughter_in_law', 'sister_in_law'
]);

export function relationshipOptionsForGender(gender: string) {
  if (gender === 'unspecified') return relationshipOptions;
  return relationshipOptions.map(([group, options]) => [group, options.filter(([value]) => {
    if (gender === 'male') return !femaleTerms.has(value);
    if (gender === 'female') return !maleTerms.has(value);
    return !maleTerms.has(value) && !femaleTerms.has(value);
  })] as const).filter(([, options]) => options.length > 0);
}
